package commands

import (
	"strings"
	"testing"

	dg "github.com/bwmarrin/discordgo"
)

func TestTeamsCommandEligibilityAndRedo(t *testing.T) {
	h := newCommandHarness(t)
	h.addMember("1", "", "", "One")
	h.addMember("2", "", "", "Two")
	h.addMember("3", "", "", "Three")
	count := commandOption("count", dg.ApplicationCommandOptionInteger, float64(2))
	h.expect(h.send("redo"), "teams has not yet been called")
	h.expect(h.send("teams", count), "0 players not enough to make 2 teams")
	h.expect(h.send("redo"), "0 players not enough to make 2 teams")
	h.send("playing", commandSub("add", memberOptions("1", "2")...))
	h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true))
	h.expect(h.send("teams", count), "Players with undefined skill:", "Players without signature:", "One", "Two")
	for _, id := range []string{"1", "2"} {
		h.send("skill", commandSub("set", commandOption("name", dg.ApplicationCommandOptionUser, id), commandOption("skill", dg.ApplicationCommandOptionInteger, float64(50))))
	}
	h.expect(h.send("redo"), "Players without signature:")
	h.send("sign", memberOptions("1", "2")...)
	message := h.send("redo")
	h.expect(message, "Teams found:", "Team 1", "Team 2", "One", "Two", "50.00")
	if strings.Count(message, "One") != 1 || strings.Count(message, "Two") != 1 {
		t.Fatal("team response repeats players", message)
	}
	num, gap, err := getLastTeamsOptions(h.guild)
	if err != nil || num != 2 || gap != 1 {
		t.Fatalf("default options: %d %v %v", num, gap, err)
	}
	h.send("playing", commandSub("remove", memberOptions("2")...))
	h.expect(h.send("redo"), "1 players not enough to make 2 teams")
	h.send("playing", commandSub("add", memberOptions("3")...))
	h.send("skill", commandSub("set", commandOption("name", dg.ApplicationCommandOptionUser, "3"), commandOption("skill", dg.ApplicationCommandOptionInteger, float64(50))))
	h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, false))
	message = h.send("redo")
	h.expect(message, "Teams found:", "One", "Three")
	if strings.Contains(message, "Two") {
		t.Fatal("redo used previous roster", message)
	}
	h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, float64(3)), commandOption("max_skill_gap", dg.ApplicationCommandOptionInteger, float64(9)))
	num, gap, err = getLastTeamsOptions(h.guild)
	if err != nil || num != 3 || gap != 9 {
		t.Fatal("failed teams did not replace saved options")
	}
	h.expect(h.send("redo"), "2 players not enough to make 3 teams")
	h.send("skill", commandSub("set", commandOption("name", dg.ApplicationCommandOptionUser, "3"), commandOption("skill", dg.ApplicationCommandOptionInteger, float64(99))))
	h.expect(h.send("teams", count, commandOption("max_skill_gap", dg.ApplicationCommandOptionInteger, float64(0))), "No valid team. Best option:", "One", "Three")
	h.assertReload()
}

func TestTeamsCommandGuildIsolationAndRestart(t *testing.T) {
	h := newCommandHarness(t)
	other := h.addGuild("second")
	h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true))
	h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, float64(4)))
	h.expect(h.sendAt("second", "allowed", "redo"), "teams has not yet been called")
	settings, err := other.GetSettings()
	if err != nil || settings.RequireSignatures {
		t.Fatal("guild settings leaked", err)
	}
	if err := h.data.SaveGuest("g1", "First", 20, true); err != nil {
		t.Fatal(err)
	}
	if err := h.data.AddPlayingUsers("g1"); err != nil {
		t.Fatal(err)
	}
	h.expect(h.sendAt("second", "allowed", "playing", commandSub("show_all")), "The playing group is empty")
	if players, err := other.GetPlayers(); err != nil || len(players) != 0 {
		t.Fatal("players leaked", err)
	}
	setLastTeamsOptionsServerIDs([]string{h.guild, "second"})
	h.expect(h.send("redo"), "teams has not yet been called")
	h.assertReload()
}

func TestCommandContinuationWorkflow(t *testing.T) {
	h := newCommandHarness(t)
	for _, name := range []string{"First", "Second"} {
		if err := h.data.SaveGuest("g"+name, strings.Repeat("Player", 250), 50, true); err != nil {
			t.Fatal(err)
		}
	}
	message := h.send("skill", commandSub("show_all"))
	h.expect(message, "/continue to show more")
	h.expect(h.sendAt(h.guild, "other-allowed", "continue"), "Player")
	h.expect(h.send("continue"), "no response output to continue")
}

func TestMalformedCommandKnownDefects(t *testing.T) {
	for _, name := range []string{"skill", "playing", "guest", "teams"} {
		t.Run(name+" missing options panics", func(t *testing.T) {
			h := newCommandHarness(t)
			defer func() {
				if recover() == nil {
					t.Fatal("expected current missing-option panic")
				}
			}()
			h.send(name)
		})
	}
	for _, name := range []string{"skill", "playing", "guest"} {
		t.Run(name+" unknown subcommand ignored", func(t *testing.T) {
			h := newCommandHarness(t)
			if message := h.send(name, commandSub("unknown")); message != "" || len(h.requests) != 0 {
				t.Fatal("unknown subcommand not ignored")
			}
		})
	}
	t.Run("zero team count accepts empty teams", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := h.data.SaveGuest("g1", "Player", 20, true); err != nil {
			t.Fatal(err)
		}
		if err := h.data.AddPlayingUsers("g1"); err != nil {
			t.Fatal(err)
		}
		message := h.send("teams", commandOption("count", dg.ApplicationCommandOptionInteger, float64(0)))
		h.expect(message, "Teams found:")
		if strings.Contains(message, "Player") || strings.Contains(message, "Team 1") {
			t.Fatal("current zero count should omit all players", message)
		}
	})
}
