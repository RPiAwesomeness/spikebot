package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	dg "github.com/bwmarrin/discordgo"
)

// failureBlockPath returns a path whose parent is a regular file, so any
// attempt to create a directory or file beneath it fails deterministically
// with "not a directory" on every platform.
func failureBlockPath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(p, "child")
}

// failureCorruptFile writes invalid JSON for the named persistent file in dir.
// Callers must not have loaded the corresponding store yet, or the corrupt
// contents will never be read.
func failureCorruptFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
}

func failureDiskSettings(t *testing.T, path string) Settings {
	t.Helper()
	settings, err := dataAt(path).GetSettings()
	if err != nil {
		t.Fatalf("disk settings: %v", err)
	}
	return settings
}

func failureDiskPlayer(t *testing.T, path, id string) (Player, bool) {
	t.Helper()
	player, found, err := dataAt(path).GetPlayer(id)
	if err != nil {
		t.Fatalf("disk player %q: %v", id, err)
	}
	return player, found
}

func failureDiskPlayingCount(t *testing.T, path string) int {
	t.Helper()
	count, err := dataAt(path).GetPlayingCount()
	if err != nil {
		t.Fatalf("disk playing count: %v", err)
	}
	return count
}

func TestCommandFailureSettingsStorage(t *testing.T) {
	t.Run("save", func(t *testing.T) {
		h := newCommandHarness(t)
		if _, err := h.data.GetSettings(); err != nil {
			t.Fatal(err)
		}
		original := h.data.Settings.filePath
		h.data.Settings.filePath = failureBlockPath(t)
		h.expect(h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true)), "not a directory")
		cached, err := h.data.GetSettings()
		if err != nil || !cached.RequireSignatures {
			t.Fatalf("cached: %+v %v", cached, err)
		}
		if disk := failureDiskSettings(t, original); disk.RequireSignatures {
			t.Fatalf("disk: %+v", disk)
		}
	})
	t.Run("save noop and change", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SetSignatureRequirement(true); err != nil {
			t.Fatal(err)
		}
		original := h.data.Settings.filePath
		h.data.Settings.filePath = failureBlockPath(t)
		// Requiring an already-required setting is not dirty, so no save is attempted.
		h.expect(h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true)), "Signatures now required")
		// Changing the value attempts a save, which fails; cache keeps the new value.
		h.expect(h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, false)), "not a directory")
		cached, err := h.data.GetSettings()
		if err != nil || cached.RequireSignatures {
			t.Fatalf("cached: %+v %v", cached, err)
		}
		if disk := failureDiskSettings(t, original); !disk.RequireSignatures {
			t.Fatalf("disk: %+v", disk)
		}
	})
	t.Run("corrupt", func(t *testing.T) {
		h := newCommandHarness(t)
		for _, id := range []string{"1", "2"} {
			if err := h.data.SaveGuest(id, "Player"+id, 50, true); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.data.AddPlayingUsers("1", "2"); err != nil {
			t.Fatal(err)
		}
		failureCorruptFile(t, h.data.Settings.filePath, settingsFileName)
		h.expect(h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true)), "unexpected end of JSON input")
		h.expect(h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, 2)), "unexpected end of JSON input")
		h.expect(h.send("redo"), "unexpected end of JSON input")
		if _, err := h.data.GetSettings(); err == nil {
			t.Fatal("corrupt settings unexpectedly loaded")
		}
	})
}

func TestCommandFailurePlayingSave(t *testing.T) {
	for _, action := range []string{"add", "remove", "clear"} {
		t.Run(action, func(t *testing.T) {
			h := newCommandHarness(t)
			h.addMember("1", "", "", "One")
			if err := h.data.SaveGuest("1", "One", 5, true); err != nil {
				t.Fatal(err)
			}
			if action != "add" {
				if err := h.data.AddPlayingUsers("1"); err != nil {
					t.Fatal(err)
				}
			} else if _, err := h.data.GetPlayingCount(); err != nil {
				t.Fatal(err)
			}
			original := h.data.Playing.filePath
			h.data.Playing.filePath = failureBlockPath(t)
			opts := memberOptions("1")
			if action == "clear" {
				opts = nil
			}
			h.expect(h.send("playing", commandSub(action, opts...)), "not a directory")
			cached, err := h.data.GetPlayingCount()
			if err != nil {
				t.Fatal(err)
			}
			if action == "add" {
				if cached != 1 || failureDiskPlayingCount(t, original) != 0 {
					t.Fatalf("add: cache=%d disk=%d", cached, failureDiskPlayingCount(t, original))
				}
			} else if cached != 0 || failureDiskPlayingCount(t, original) != 1 {
				t.Fatalf("%s: cache=%d disk=%d", action, cached, failureDiskPlayingCount(t, original))
			}
		})
	}
	t.Run("noops", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "One")
		h.addMember("2", "", "", "Two")
		if err := h.data.SaveGuest("1", "One", 5, true); err != nil {
			t.Fatal(err)
		}
		if err := h.data.AddPlayingUsers("1"); err != nil {
			t.Fatal(err)
		}
		original := h.data.Playing.filePath
		h.data.Playing.filePath = failureBlockPath(t)
		// Adding a present user and removing an absent one are not dirty.
		h.expect(h.send("playing", commandSub("add", memberOptions("1")...)), "Added")
		h.expect(h.send("playing", commandSub("remove", memberOptions("2")...)), "Removed")
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 1 {
			t.Fatalf("cache=%d err=%v", cached, err)
		}
		if disk := failureDiskPlayingCount(t, original); disk != 1 {
			t.Fatalf("disk=%d", disk)
		}
	})
}

func TestCommandFailurePlayerSave(t *testing.T) {
	for _, action := range []string{"set", "increase", "decrease", "sign", "unsign"} {
		t.Run(action, func(t *testing.T) {
			h := newCommandHarness(t)
			h.addMember("1", "", "", "One")
			signed := action == "unsign"
			if err := h.data.SaveGuest("1", "One", 10, signed); err != nil {
				t.Fatal(err)
			}
			original := h.data.Players.filePath
			h.data.Players.filePath = failureBlockPath(t)
			var msg string
			if action == "sign" || action == "unsign" {
				msg = h.send(action, memberOptions("1")...)
			} else {
				opt := "amount"
				if action == "set" {
					opt = "skill"
				}
				msg = h.send("skill", commandSub(action, commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption(opt, dg.ApplicationCommandOptionInteger, 3)))
			}
			h.expect(msg, "not a directory")
			wantSkill := 10
			switch action {
			case "set":
				wantSkill = 3
			case "increase":
				wantSkill = 13
			case "decrease":
				wantSkill = 7
			}
			if cached := h.player("1"); cached.Skill != wantSkill || cached.Signed != (action == "sign") {
				t.Fatalf("cache=%+v want skill=%d signed=%v", cached, wantSkill, action == "sign")
			}
			disk, found := failureDiskPlayer(t, original, "1")
			if !found || disk.Skill != 10 || disk.Signed != signed {
				t.Fatalf("disk=%+v found=%v want skill=10 signed=%v", disk, found, signed)
			}
		})
	}
	t.Run("noops", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "One")
		if err := h.data.SaveGuest("1", "One", 99, false); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		// Setting the current value and increasing a clamped maximum are not dirty.
		h.expect(h.send("skill", commandSub("set", commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption("skill", dg.ApplicationCommandOptionInteger, 99))), "99")
		h.expect(h.send("skill", commandSub("increase", commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption("amount", dg.ApplicationCommandOptionInteger, 1))), "99")
		if cached := h.player("1"); cached.Skill != 99 {
			t.Fatalf("cache=%+v", cached)
		}
		if disk, _ := failureDiskPlayer(t, original, "1"); disk.Skill != 99 {
			t.Fatalf("disk=%+v", disk)
		}
	})
	t.Run("sign multiple", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "One")
		h.addMember("2", "", "", "Two")
		if err := h.data.SaveGuest("1", "One", 10, false); err != nil {
			t.Fatal(err)
		}
		if err := h.data.SaveGuest("2", "Two", 10, false); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("sign", memberOptions("1", "2")...), "not a directory")
		for _, id := range []string{"1", "2"} {
			if cached := h.player(id); !cached.Signed {
				t.Fatalf("cache %s=%+v", id, cached)
			}
			if disk, _ := failureDiskPlayer(t, original, id); disk.Signed {
				t.Fatalf("disk %s=%+v", id, disk)
			}
		}
	})
}

func TestCommandFailureUpdateNamesPartialWrites(t *testing.T) {
	t.Run("rename save", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "New", "", "One")
		if err := h.data.SaveUserName("1", "Old"); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("update_names"), "not a directory")
		if disk, _ := failureDiskPlayer(t, original, "1"); disk.Name != "Old" {
			t.Fatalf("disk=%+v", disk)
		}
		if cached := h.player("1"); cached.Name != "New" {
			t.Fatalf("cache=%+v", cached)
		}
	})
	t.Run("rename noop", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "Same", "", "One")
		if err := h.data.SaveUserName("1", "Same"); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("update_names"), "Updated the names of all tracked players")
		if disk, _ := failureDiskPlayer(t, original, "1"); disk.Name != "Same" {
			t.Fatalf("disk=%+v", disk)
		}
	})
	t.Run("delete players save", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SaveUserName("1", "Departed"); err != nil {
			t.Fatal(err)
		}
		if err := h.data.AddPlayingUsers("1"); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("update_names"), "not a directory")
		// The playing removal is saved before the player deletion fails.
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 0 {
			t.Fatalf("cache playing=%d err=%v", cached, err)
		}
		if _, found := failureDiskPlayer(t, original, "1"); !found {
			t.Fatal("disk player deleted despite failed save")
		}
		if disk := failureDiskPlayingCount(t, original); disk != 0 {
			t.Fatalf("disk playing=%d", disk)
		}
		if _, found, err := h.data.GetPlayer("1"); err != nil || found {
			t.Fatalf("cache player found=%v err=%v", found, err)
		}
	})
	t.Run("delete playing save", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SaveUserName("1", "Departed"); err != nil {
			t.Fatal(err)
		}
		if err := h.data.AddPlayingUsers("1"); err != nil {
			t.Fatal(err)
		}
		original := h.data.Playing.filePath
		h.data.Playing.filePath = failureBlockPath(t)
		h.expect(h.send("update_names"), "not a directory")
		// The playing removal fails first, so the player store is untouched;
		// the playing cache was mutated before its save failed.
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 0 {
			t.Fatalf("cache playing=%d err=%v", cached, err)
		}
		if disk := failureDiskPlayingCount(t, original); disk != 1 {
			t.Fatalf("disk playing=%d", disk)
		}
		if cached := h.player("1"); cached.Name != "Departed" {
			t.Fatalf("cache=%+v", cached)
		}
		if _, found := failureDiskPlayer(t, original, "1"); !found {
			t.Fatal("disk player missing")
		}
	})
}

func TestCommandFailureCorruptPlayers(t *testing.T) {
	t.Run("member fetch", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "One")
		h.addMember("2", "", "", "Two")
		failureCorruptFile(t, h.data.Players.filePath, playerDataFileName)
		// Single-user lookups (getUserName) all fail at load.
		h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), "unexpected end of JSON input")
		h.expect(h.send("skill", commandSub("set", commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption("skill", dg.ApplicationCommandOptionInteger, 3))), "unexpected end of JSON input")
		h.expect(h.send("skill", commandSub("increase", commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption("amount", dg.ApplicationCommandOptionInteger, 1))), "unexpected end of JSON input")
		h.expect(h.send("skill", commandSub("decrease", commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption("amount", dg.ApplicationCommandOptionInteger, 1))), "unexpected end of JSON input")
		// Bulk lookups (getUserNames) fail before any member fetch.
		h.expect(h.send("playing", commandSub("add", memberOptions("1")...)), "error loading players", "unexpected end of JSON input")
		h.expect(h.send("playing", commandSub("remove", memberOptions("1", "2")...)), "error loading players", "unexpected end of JSON input")
		h.expect(h.send("sign", memberOptions("1")...), "error loading players", "unexpected end of JSON input")
		h.expect(h.send("unsign", memberOptions("1", "2")...), "error loading players", "unexpected end of JSON input")
		h.expect(h.send("skill", commandSub("show_all")), "unexpected end of JSON input")
		h.expect(h.send("update_names"), "unexpected end of JSON input")
		if _, err := h.data.GetPlayers(); err == nil {
			t.Fatal("corrupt players unexpectedly loaded")
		}
	})
	t.Run("playing show and teams", func(t *testing.T) {
		h := newCommandHarness(t)
		// Seed only the playing store, leaving Players unloaded.
		if err := h.data.AddPlayingUsers("1"); err != nil {
			t.Fatal(err)
		}
		failureCorruptFile(t, h.data.Players.filePath, playerDataFileName)
		h.expect(h.send("playing", commandSub("show_all")), "unexpected end of JSON input")
		h.expect(h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, 2)), "unexpected end of JSON input")
	})
	t.Run("ignored name save on show", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "New")
		if _, err := h.data.GetPlayers(); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		// getUserName ignores the failed SaveUserName, so show still reports -1.
		h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), "New", "-1")
		if cached := h.player("1"); cached.Name != "New" || cached.Skill != -1 {
			t.Fatalf("cache=%+v", cached)
		}
		if _, found := failureDiskPlayer(t, original, "1"); found {
			t.Fatal("player persisted despite failed save")
		}
	})
	t.Run("ignored name save creates orphan on playing add", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "New")
		if _, err := h.data.GetPlayers(); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("playing", commandSub("add", memberOptions("1")...)), "Added", "1 in playing group")
		h.count(1)
		if _, found := failureDiskPlayer(t, original, "1"); found {
			t.Fatal("player persisted despite failed save")
		}
		if disk := failureDiskPlayingCount(t, original); disk != 1 {
			t.Fatalf("disk playing=%d", disk)
		}
		// The cache holds the ignored save, so only a fresh reload sees the orphan.
		if _, err := dataAt(original).GetPlaying(); err == nil || !strings.Contains(err.Error(), "playing userID not found in list of players") {
			t.Fatalf("fresh GetPlaying err=%v", err)
		}
	})
}

func TestCommandFailureCorruptPlaying(t *testing.T) {
	t.Run("show and mutate", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "One")
		// Seed only Players, leaving Playing unloaded.
		if err := h.data.SaveUserName("1", "One"); err != nil {
			t.Fatal(err)
		}
		failureCorruptFile(t, h.data.Playing.filePath, playingListFileName)
		h.expect(h.send("playing", commandSub("show_all")), "unexpected end of JSON input")
		h.expect(h.send("playing", commandSub("add", memberOptions("1")...)), "unexpected end of JSON input")
		h.expect(h.send("playing", commandSub("remove", memberOptions("1")...)), "unexpected end of JSON input")
		h.expect(h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, 2)), "unexpected end of JSON input")
		if _, err := h.data.GetPlayingCount(); err == nil {
			t.Fatal("corrupt playing list unexpectedly loaded")
		}
	})
	t.Run("clear replaces corrupt file", func(t *testing.T) {
		h := newCommandHarness(t)
		// ClearPlayingUsers does not Load first, so it overwrites corrupt data.
		failureCorruptFile(t, h.data.Playing.filePath, playingListFileName)
		h.expect(h.send("playing", commandSub("clear")), "Cleared all users from playing")
		if disk := failureDiskPlayingCount(t, h.data.Playing.filePath); disk != 0 {
			t.Fatalf("disk playing=%d", disk)
		}
	})
	t.Run("guest playing only", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SaveGuest("g1", "Guest", 10, false); err != nil {
			t.Fatal(err)
		}
		failureCorruptFile(t, h.data.Playing.filePath, playingListFileName)
		h.expect(guestTestGroup(h, "playing", "add", guestTestRoles("1")...), "unexpected end of JSON input")
		h.expect(guestTestGroup(h, "playing", "remove", guestTestRoles("1")...), "unexpected end of JSON input")
		// Guest skill/sign do not touch the playing store.
		h.expect(guestTestGroup(h, "skill", "show", guestTestRole("1")), "Guest", "10")
		h.expect(h.send("guest", commandSub("sign", guestTestRoles("1")...)), "Marked guest")
		if cached := h.player("g1"); !cached.Signed {
			t.Fatalf("cache=%+v", cached)
		}
	})
	t.Run("guest create add", func(t *testing.T) {
		h := newCommandHarness(t)
		if _, err := h.data.GetPlayers(); err != nil {
			t.Fatal(err)
		}
		if _, err := h.data.GetPlayingCount(); err != nil {
			t.Fatal(err)
		}
		original := h.data.Playing.filePath
		h.data.Playing.filePath = failureBlockPath(t)
		msg := guestTestCreate(h, "Alice", 1)
		h.expect(msg, "Created guest", "Encountered error adding guest")
		if h.roles["1"] != "Alice guest" {
			t.Fatalf("roles=%v", h.roles)
		}
		if _, found := failureDiskPlayer(t, original, "g1"); !found {
			t.Fatal("guest not persisted before playing add")
		}
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 1 {
			t.Fatalf("cache playing=%d err=%v", cached, err)
		}
		if disk := failureDiskPlayingCount(t, original); disk != 0 {
			t.Fatalf("disk playing=%d", disk)
		}
	})
}

func TestCommandFailureGuestStorage(t *testing.T) {
	for _, action := range []string{"set", "increase", "decrease", "sign", "unsign", "add", "remove"} {
		t.Run(action, func(t *testing.T) {
			h := newCommandHarness(t)
			signed := action == "unsign"
			if err := h.data.SaveGuest("g1", "Guest", 10, signed); err != nil {
				t.Fatal(err)
			}
			original := h.data.Players.filePath
			switch action {
			case "add":
				if _, err := h.data.GetPlayingCount(); err != nil {
					t.Fatal(err)
				}
				h.data.Playing.filePath = failureBlockPath(t)
			case "remove":
				if err := h.data.AddPlayingUsers("g1"); err != nil {
					t.Fatal(err)
				}
				h.data.Playing.filePath = failureBlockPath(t)
			default:
				h.data.Players.filePath = failureBlockPath(t)
			}
			var msg string
			switch action {
			case "add", "remove":
				msg = guestTestGroup(h, "playing", action, guestTestRoles("1")...)
			case "sign", "unsign":
				msg = h.send("guest", commandSub(action, guestTestRoles("1")...))
			default:
				msg = guestTestGroup(h, "skill", action, guestTestRole("1"), guestTestSkillOption(action, 3))
			}
			h.expect(msg, "not a directory")
			if action == "add" || action == "remove" {
				wantCached, wantDisk := 1, 0
				if action == "remove" {
					wantCached, wantDisk = 0, 1
				}
				if cached, err := h.data.GetPlayingCount(); err != nil || cached != wantCached {
					t.Fatalf("cache playing=%d err=%v want=%d", cached, err, wantCached)
				}
				if disk := failureDiskPlayingCount(t, original); disk != wantDisk {
					t.Fatalf("disk playing=%d want=%d", disk, wantDisk)
				}
				return
			}
			wantSkill := 10
			switch action {
			case "set":
				wantSkill = 3
			case "increase":
				wantSkill = 13
			case "decrease":
				wantSkill = 7
			}
			wantSigned := action == "sign"
			if cached := h.player("g1"); cached.Skill != wantSkill || cached.Signed != wantSigned {
				t.Fatalf("cache=%+v want skill=%d signed=%v", cached, wantSkill, wantSigned)
			}
			disk, found := failureDiskPlayer(t, original, "g1")
			if !found || disk.Skill != 10 || disk.Signed != signed {
				t.Fatalf("disk=%+v found=%v want skill=10 signed=%v", disk, found, signed)
			}
		})
	}
	t.Run("invalid only attempts no save", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SaveGuest("g1", "Guest", 10, false); err != nil {
			t.Fatal(err)
		}
		if _, err := h.data.GetPlayingCount(); err != nil {
			t.Fatal(err)
		}
		h.data.Players.filePath = failureBlockPath(t)
		h.data.Playing.filePath = failureBlockPath(t)
		for _, action := range []string{"set", "increase", "decrease", "show"} {
			opts := []*dg.ApplicationCommandInteractionDataOption{guestTestRole("999")}
			if action != "show" {
				opts = append(opts, guestTestSkillOption(action, 1))
			}
			h.expect(guestTestGroup(h, "skill", action, opts...), "does not represent a guest")
		}
		for _, action := range []string{"sign", "unsign"} {
			h.expect(h.send("guest", commandSub(action, guestTestRoles("999")...)), "did not represent a guest")
		}
		for _, action := range []string{"add", "remove"} {
			h.expect(guestTestGroup(h, "playing", action, guestTestRoles("999")...), "did not represent a guest")
		}
		if cached := h.player("g1"); cached.Skill != 10 || cached.Signed {
			t.Fatalf("cache=%+v", cached)
		}
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 0 {
			t.Fatalf("cache playing=%d err=%v", cached, err)
		}
	})
	t.Run("create players save", func(t *testing.T) {
		h := newCommandHarness(t)
		if _, err := h.data.GetPlayers(); err != nil {
			t.Fatal(err)
		}
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		msg := guestTestCreate(h, "Alice", 1)
		if strings.Contains(msg, "Created guest") || !strings.Contains(msg, "not a directory") {
			t.Fatalf("response %q", msg)
		}
		if h.roles["1"] != "Alice guest" {
			t.Fatalf("roles=%v", h.roles)
		}
		if cached := h.player("g1"); cached.Name != "Alice" || cached.Skill != 1 {
			t.Fatalf("cache=%+v", cached)
		}
		if _, found := failureDiskPlayer(t, original, "g1"); found {
			t.Fatal("guest persisted despite failed save")
		}
	})
	t.Run("rename players save", func(t *testing.T) {
		h := newCommandHarness(t)
		h.expect(guestTestCreate(h, "Alice", 1), "Created guest")
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("guest", commandSub("rename", guestTestOldName("1"), guestTestNewName("New"))), "not a directory")
		if h.roles["1"] != "New guest" {
			t.Fatalf("roles=%v", h.roles)
		}
		if cached := h.player("g1"); cached.Name != "New" {
			t.Fatalf("cache=%+v", cached)
		}
		if disk, _ := failureDiskPlayer(t, original, "g1"); disk.Name != "Alice" {
			t.Fatalf("disk=%+v", disk)
		}
	})
	t.Run("delete players save", func(t *testing.T) {
		h := newCommandHarness(t)
		h.expect(guestTestCreate(h, "Alice", 1), "Created guest")
		original := h.data.Players.filePath
		h.data.Players.filePath = failureBlockPath(t)
		h.expect(h.send("guest", commandSub("delete", guestTestRole("1"))), "not a directory")
		if _, found, err := h.data.GetPlayer("g1"); err != nil || found {
			t.Fatalf("cache found=%v err=%v", found, err)
		}
		if _, found := failureDiskPlayer(t, original, "g1"); !found {
			t.Fatal("disk guest deleted despite failed save")
		}
		if disk := failureDiskPlayingCount(t, original); disk != 0 {
			t.Fatalf("disk playing=%d", disk)
		}
		if _, ok := h.roles["1"]; !ok {
			t.Fatal("role deleted despite failed save")
		}
	})
	t.Run("delete playing save", func(t *testing.T) {
		h := newCommandHarness(t)
		h.expect(guestTestCreate(h, "Alice", 1), "Created guest")
		original := h.data.Playing.filePath
		h.data.Playing.filePath = failureBlockPath(t)
		h.expect(h.send("guest", commandSub("delete", guestTestRole("1"))), "not a directory")
		if cached, err := h.data.GetPlayingCount(); err != nil || cached != 0 {
			t.Fatalf("cache playing=%d err=%v", cached, err)
		}
		if disk := failureDiskPlayingCount(t, original); disk != 1 {
			t.Fatalf("disk playing=%d", disk)
		}
		if cached := h.player("g1"); cached.Name != "Alice" {
			t.Fatalf("cache=%+v", cached)
		}
		if _, found := failureDiskPlayer(t, original, "g1"); !found {
			t.Fatal("disk guest missing")
		}
		if _, ok := h.roles["1"]; !ok {
			t.Fatal("role deleted despite failed save")
		}
	})
	t.Run("corrupt players", func(t *testing.T) {
		h := newCommandHarness(t)
		failureCorruptFile(t, h.data.Players.filePath, playerDataFileName)
		for _, action := range []string{"set", "increase", "decrease", "show"} {
			opts := []*dg.ApplicationCommandInteractionDataOption{guestTestRole("1")}
			if action != "show" {
				opts = append(opts, guestTestSkillOption(action, 1))
			}
			h.expect(guestTestGroup(h, "skill", action, opts...), "unexpected end of JSON input")
		}
		for _, action := range []string{"sign", "unsign"} {
			h.expect(h.send("guest", commandSub(action, guestTestRoles("1")...)), "unexpected end of JSON input")
		}
		for _, action := range []string{"add", "remove"} {
			h.expect(guestTestGroup(h, "playing", action, guestTestRoles("1")...), "unexpected end of JSON input")
		}
		h.expect(h.send("guest", commandSub("show_all")), "unexpected end of JSON input")
		h.expect(h.send("guest", commandSub("delete", guestTestRole("1"))), "unexpected end of JSON input")
		h.expect(h.send("guest", commandSub("rename", guestTestOldName("1"), guestTestNewName("New"))), "unexpected end of JSON input")
		h.expect(guestTestCreate(h, "Alice", 1), "unexpected end of JSON input")
		if len(h.roles) != 0 {
			t.Fatalf("roles created with corrupt players: %v", h.roles)
		}
	})
}
