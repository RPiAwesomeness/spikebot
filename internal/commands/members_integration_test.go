package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dg "github.com/bwmarrin/discordgo"
)

func TestMemberCommandLifecycle(t *testing.T) {
	h := newCommandHarness(t)
	h.addMember("1", "Nickname", "Global", "Username")
	h.addMember("2", "", "Global Two", "User Two")
	h.expect(h.send("playing", commandSub("show_all")), "The playing group is empty")
	h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), `"Nickname" has a skill rank of -1`)
	if player := h.player("1"); player.Skill != -1 || player.Signed {
		t.Fatalf("wrong new player: %+v", player)
	}
	for _, step := range []struct {
		action string
		amount int
		want   int
	}{{"set", 99, 99}, {"increase", 99, 99}, {"decrease", 99, 0}, {"decrease", 1, 0}, {"set", 0, 0}, {"increase", 7, 7}} {
		optionName := "amount"
		if step.action == "set" {
			optionName = "skill"
		}
		message := h.send("skill", commandSub(step.action, commandOption("name", dg.ApplicationCommandOptionUser, "1"), commandOption(optionName, dg.ApplicationCommandOptionInteger, float64(step.amount))))
		h.expect(message, "Nickname", fmt.Sprint(step.want))
		if got := h.player("1").Skill; got != step.want {
			t.Fatalf("%s got %d want %d", step.action, got, step.want)
		}
		h.assertReload()
	}
	h.expect(h.send("playing", commandSub("add", memberOptions("1", "2")...)), "Added users", "2 in playing group")
	h.expect(h.send("playing", commandSub("add", memberOptions("1", "1")...)), "2 in playing group")
	h.count(2)
	h.expect(h.send("sign", memberOptions("1", "2")...), "Marked users as having signed:", "Nickname", "Global Two")
	h.expect(h.send("unsign", memberOptions("1")...), `Marked "Nickname" as not having signed`)
	if h.player("1").Signed || !h.player("2").Signed {
		t.Fatal("wrong signatures")
	}
	h.expect(h.send("skill", commandSub("show_all")), "Nickname", "Global Two")
	shown := h.send("playing", commandSub("show_all"))
	if strings.Index(shown, "Nickname") < 0 || strings.Index(shown, "Global Two") < 0 {
		t.Fatal("sorted list missing expected names", shown)
	}
	if strings.Index(shown, "Nickname") > strings.Index(shown, "Global Two") {
		t.Fatal("list not sorted by skill", shown)
	}
	h.expect(h.send("playing", commandSub("remove", memberOptions("2")...)), "Removed", "1 in playing group")
	h.expect(h.send("playing", commandSub("remove", memberOptions("2")...)), "Removed", "1 in playing group")
	h.count(1)
	h.expect(h.send("playing", commandSub("clear")), "Cleared all users from playing")
	h.count(0)
	h.expect(h.send("playing", commandSub("show_all")), "The playing group is empty")
	if players, err := h.data.GetPlayers(); err != nil || len(players) != 2 {
		t.Fatal("clear deleted records", err)
	}
	h.assertReload()
}

func TestMemberNamePrecedenceAndCurrentCacheDefect(t *testing.T) {
	for _, fixture := range []struct{ nick, global, user, want string }{{"Nick", "Global", "User", "Nick"}, {"", "Global", "User", "Global"}, {"", "", "User", "User"}} {
		t.Run(fixture.want, func(t *testing.T) {
			h := newCommandHarness(t)
			h.addMember("1", fixture.nick, fixture.global, fixture.user)
			h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), fixture.want, "-1")
			h.members[0].Nick = "Changed"
			before := len(h.requests)
			h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), "Changed")
			if len(h.requests) != before+2 {
				t.Fatal("current cache defect should cause a fetch plus callback")
			}
			if h.player("1").Name != fixture.want {
				t.Fatal("single lookup unexpectedly updated saved name")
			}
			h.expect(h.send("update_names"), "Updated the names of all tracked players")
			if h.player("1").Name != "Changed" {
				t.Fatal("update_names failed")
			}
			h.assertReload()
		})
	}
}

func TestMemberBulkMaximumAndUndefinedAdjustments(t *testing.T) {
	h := newCommandHarness(t)
	ids := make([]string, 24)
	for index := range ids {
		ids[index] = fmt.Sprint(index + 1)
		h.addMember(ids[index], "", "", fmt.Sprintf("Player%02d", index))
	}
	h.expect(h.send("playing", commandSub("add", memberOptions(ids...)...)), "24 in playing group")
	h.count(24)
	h.expect(h.send("sign", memberOptions(ids...)...), "Marked users as having signed:")
	for _, id := range ids {
		if !h.player(id).Signed {
			t.Fatal("unsigned", id)
		}
	}
	for _, action := range []string{"increase", "decrease"} {
		id := "1"
		if action == "decrease" {
			id = "2"
		}
		h.send("skill", commandSub(action, commandOption("name", dg.ApplicationCommandOptionUser, id), commandOption("amount", dg.ApplicationCommandOptionInteger, float64(1))))
		if h.player(id).Skill != 0 {
			t.Fatal("undefined skill adjustment must clamp to zero")
		}
	}
	h.send("unsign", memberOptions(ids...)...)
	h.send("playing", commandSub("remove", memberOptions(ids...)...))
	h.count(0)
	for _, id := range ids {
		if h.player(id).Signed {
			t.Fatal("still signed", id)
		}
	}
	h.assertReload()
}

func TestMemberLookupFailuresAndIncompleteListDefect(t *testing.T) {
	t.Run("single lookup failure", func(t *testing.T) {
		h := newCommandHarness(t)
		for _, name := range []string{"show", "set", "increase", "decrease"} {
			options := memberOptions("missing")
			if name != "show" {
				options = append(options, commandOption("amount", dg.ApplicationCommandOptionInteger, float64(1)))
			}
			h.expect(h.send("skill", commandSub(name, options...)), "failed to get user info")
		}
		h.expect(h.send("playing", commandSub("add", memberOptions("missing")...)), "failed to get user info")
		h.expect(h.send("sign", memberOptions("missing")...), "failed to get user info")
		h.count(0)
	})
	t.Run("bulk failure", func(t *testing.T) {
		h := newCommandHarness(t)
		h.fail = func(r commandRequest) bool { return r.Method == "GET" }
		h.expect(h.send("playing", commandSub("add", memberOptions("1", "2")...)), "failed to get users' info")
		h.count(0)
	})
	t.Run("incomplete list creates orphan", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "Found")
		h.expect(h.send("playing", commandSub("add", memberOptions("1", "missing")...)), "Found", "2 in playing group")
		h.expect(h.send("playing", commandSub("show_all")), "playing userID not found in list of players")
		h.expect(h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, float64(2))), "playing userID not found")
		h.assertReload()
	})
	t.Run("remove discovers player", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "New")
		message := h.send("playing", commandSub("remove", memberOptions("1")...))
		h.expect(message, `Removed "New" from playing`)
		if strings.Contains(message, "in playing group") {
			t.Fatal("zero suffix should be omitted")
		}
		h.player("1")
		h.count(0)
		h.assertReload()
	})
}

func TestUpdateNamesPreservesGuestsAndDeletesUnfetchedMembers(t *testing.T) {
	h := newCommandHarness(t)
	h.addMember("1", "New Nick", "", "User")
	for id, name := range map[string]string{"1": "Old", "2": "Departed", "g7": "Guest"} {
		if err := h.data.SaveUserName(id, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.data.AddPlayingUsers("1", "2", "g7"); err != nil {
		t.Fatal(err)
	}
	h.expect(h.send("update_names"), "Updated the names", "Removed players no longer in the server:", "Departed")
	if _, found, err := h.data.GetPlayer("2"); err != nil || found {
		t.Fatal("unfetched member not removed", err)
	}
	if h.player("1").Name != "New Nick" || h.player("g7").Name != "Guest" {
		t.Fatal("wrong updated records")
	}
	h.count(2)
	h.assertReload()
	request := h.requests[0]
	if request.Query != "limit=1000" {
		t.Fatalf("expected unpaginated limit=1000, got %q", request.Query)
	}
	h.fail = func(r commandRequest) bool { return r.Method == "GET" }
	h.expect(h.send("update_names"), "simulated failure")
	h.assertReload()
}

func TestCommandStorageFailuresAndIgnoredNameSaveDefect(t *testing.T) {
	t.Run("corrupt players", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := os.WriteFile(filepath.Join(h.data.Players.filePath, "playerData.json"), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"skill", "guest", "playing"} {
			h.expect(h.send(name, commandSub("show_all")), "unexpected end of JSON input")
		}
	})
	t.Run("ignored name save lets show report zero", func(t *testing.T) {
		h := newCommandHarness(t)
		h.addMember("1", "", "", "New")
		blocked := filepath.Join(t.TempDir(), "blocked")
		if err := os.WriteFile(blocked, []byte("file"), 0600); err != nil {
			t.Fatal(err)
		}
		h.data.Players.filePath = blocked
		h.data.Players.isLoaded = true
		h.data.Players.object = map[string]Player{}
		h.expect(h.send("skill", commandSub("show", memberOptions("1")...)), "New", "-1")
		if h.player("1").Skill != -1 {
			t.Fatal("failed save should still mutate cache")
		}
		fresh := newServerData(h.guild)
		fresh.Players.filePath = blocked
		if _, err := fresh.GetPlayers(); err == nil {
			t.Fatal("expected inaccessible persisted state")
		}
	})
}
