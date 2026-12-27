package commands

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dg "github.com/bwmarrin/discordgo"
)

func guestTestRole(id string) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("name", dg.ApplicationCommandOptionRole, id)
}
func guestTestName(name string) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("name", dg.ApplicationCommandOptionString, name)
}
func guestTestNumber(n int) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("skill", dg.ApplicationCommandOptionInteger, n)
}
func guestTestSkillOption(action string, n int) *dg.ApplicationCommandInteractionDataOption {
	if action == "set" {
		return guestTestNumber(n)
	}
	return guestTestAmount(n)
}
func guestTestAmount(n int) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("amount", dg.ApplicationCommandOptionInteger, n)
}
func guestTestOldName(id string) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("old_name", dg.ApplicationCommandOptionRole, id)
}
func guestTestNewName(name string) *dg.ApplicationCommandInteractionDataOption {
	return commandOption("new_name", dg.ApplicationCommandOptionString, name)
}
func guestTestCreate(h *commandHarness, name string, skill int, signed ...bool) string {
	opts := []*dg.ApplicationCommandInteractionDataOption{guestTestName(name), guestTestNumber(skill)}
	if len(signed) > 0 {
		opts = append(opts, commandOption("signed", dg.ApplicationCommandOptionBoolean, signed[0]))
	}
	return h.send("guest", commandSub("create", opts...))
}
func guestTestRoles(ids ...string) []*dg.ApplicationCommandInteractionDataOption {
	opts := make([]*dg.ApplicationCommandInteractionDataOption, len(ids))
	for i, id := range ids {
		opts[i] = commandOption(fmt.Sprintf("name_%d", i+1), dg.ApplicationCommandOptionRole, id)
	}
	return opts
}
func guestTestGroup(h *commandHarness, group, sub string, opts ...*dg.ApplicationCommandInteractionDataOption) string {
	return h.send(group, commandGroup("guest", commandSub(sub, opts...)))
}

func TestGuestsIntegrationLifecycle(t *testing.T) {
	h := newCommandHarness(t)
	h.expect(guestTestCreate(h, "Alice", 4), "Created guest", "Alice")
	h.expect(guestTestCreate(h, "Bob", 8, true), "Created guest", "Bob")
	if h.player("g1").Signed || !h.player("g2").Signed || h.roles["1"] != "Alice guest" {
		t.Fatal("incorrect created guests or roles")
	}
	h.count(2)
	h.expect(h.send("guest", commandSub("show_all")), "Alice", "Bob")
	h.expect(h.send("guest", commandSub("sign", guestTestRoles("1", "999", "1")...)), "did not represent a guest", "Alice")
	if !h.player("g1").Signed {
		t.Fatal("sign did not persist")
	}
	h.expect(h.send("guest", commandSub("unsign", guestTestRoles("1", "2")...)), "not having signed")
	if h.player("g1").Signed || h.player("g2").Signed {
		t.Fatal("unsign failed")
	}
	h.expect(guestTestGroup(h, "skill", "set", guestTestRole("1"), guestTestNumber(98)), "98")
	h.expect(guestTestGroup(h, "skill", "increase", guestTestRole("1"), guestTestAmount(20)), "99")
	h.expect(guestTestGroup(h, "skill", "decrease", guestTestRole("1"), guestTestAmount(99)), "0")
	h.expect(guestTestGroup(h, "skill", "show", guestTestRole("1")), "Alice", "0")
	h.expect(guestTestGroup(h, "playing", "remove", guestTestRoles("1", "999", "1")...), "did not represent a guest", "Alice")
	h.count(1)
	h.expect(guestTestGroup(h, "playing", "add", guestTestRoles("1", "1")...), "Alice")
	h.count(2)
	h.expect(h.send("guest", commandSub("rename", guestTestOldName("1"), guestTestNewName("Carol"))), "Renamed", "Carol")
	if h.player("g1").Name != "Carol" || h.roles["1"] != "Carol guest" {
		t.Fatal("rename failed")
	}
	h.assertReload()
	h.expect(h.send("guest", commandSub("delete", guestTestRole("1"))), "Deleted guest", "Carol")
	if _, ok := h.roles["1"]; ok {
		t.Fatal("role not deleted")
	}
	h.count(1)
	h.assertReload()
}

func TestGuestsIntegrationInvalidAndCollisions(t *testing.T) {
	h := newCommandHarness(t)
	if err := h.data.SaveUserName("member", "Shared"); err != nil {
		t.Fatal(err)
	}
	h.expect(guestTestCreate(h, "Shared", 1), "already exists")
	h.expect(guestTestCreate(h, "One", 1, false), "Created")
	if h.player("g1").Signed {
		t.Fatal("explicit false ignored")
	}
	h.expect(guestTestCreate(h, "One", 1), "already exists")
	h.expect(guestTestCreate(h, "Two", 1), "Created")
	h.expect(h.send("guest", commandSub("rename", guestTestOldName("2"), guestTestNewName("One"))), "Renamed")
	if h.player("g2").Name != "One" {
		t.Fatal("duplicate rename behavior changed")
	}
	for _, sub := range []string{"delete", "rename"} {
		opts := []*dg.ApplicationCommandInteractionDataOption{guestTestRole("999")}
		if sub == "rename" {
			opts[0] = guestTestOldName("999")
			opts = append(opts, guestTestNewName("X"))
		}
		h.expect(h.send("guest", commandSub(sub, opts...)), "does not represent a guest")
	}
	for _, sub := range []string{"set", "increase", "decrease", "show"} {
		opts := []*dg.ApplicationCommandInteractionDataOption{guestTestRole("999")}
		if sub != "show" {
			opts = append(opts, guestTestAmount(1))
		}
		h.expect(guestTestGroup(h, "skill", sub, opts...), "does not represent a guest")
	}
	for _, sub := range []string{"sign", "unsign"} {
		h.expect(h.send("guest", commandSub(sub, guestTestRoles("999", "998")...)), "did not represent a guest")
	}
	for _, sub := range []string{"add", "remove"} {
		h.expect(guestTestGroup(h, "playing", sub, guestTestRoles("999", "998")...), "did not represent a guest")
	}
	h.count(2)
	h.assertReload()
}

func TestGuestsIntegrationHTTPFailures(t *testing.T) {
	h := newCommandHarness(t)
	h.fail = func(r commandRequest) bool { return r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/roles") }
	h.expect(guestTestCreate(h, "Fail", 1), "simulated failure")
	if len(h.roles) != 0 {
		t.Fatal("role created after failed request")
	}
	h.fail = nil
	h.expect(guestTestCreate(h, "Alice", 1), "Created")
	h.fail = func(r commandRequest) bool {
		return r.Method == http.MethodPatch && strings.Contains(r.Path, "/roles/")
	}
	h.expect(h.send("guest", commandSub("rename", guestTestOldName("1"), guestTestNewName("New"))), "simulated failure")
	if h.player("g1").Name != "Alice" || h.roles["1"] != "Alice guest" {
		t.Fatal("failed edit changed state")
	}
	h.fail = func(r commandRequest) bool {
		return r.Method == http.MethodDelete && strings.Contains(r.Path, "/roles/")
	}
	h.expect(h.send("guest", commandSub("delete", guestTestRole("1"))), "Deleted guest")
	if h.roles["1"] != "Alice guest" {
		t.Fatal("failed deletion removed role")
	}
	if _, ok, err := h.data.GetPlayer("g1"); err != nil || ok {
		t.Fatalf("player still present: %v %v", ok, err)
	}
	h.count(0)
	h.assertReload()
}

func TestGuestsIntegrationStorageFailures(t *testing.T) {
	for _, action := range []string{"create", "rename"} {
		t.Run(action, func(t *testing.T) {
			h := newCommandHarness(t)
			if action == "rename" {
				h.expect(guestTestCreate(h, "Alice", 1), "Created")
			} else {
				if _, err := h.data.GetPlayers(); err != nil {
					t.Fatal(err)
				}
			}
			blocked := filepath.Join(t.TempDir(), "blocked")
			if err := os.WriteFile(blocked, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			h.data.Players.filePath = filepath.Join(blocked, "child")
			if action == "create" {
				msg := guestTestCreate(h, "Alice", 1)
				if msg == "" || strings.Contains(msg, "Created guest") {
					t.Fatalf("unexpected response %q", msg)
				}
				if h.roles["1"] != "Alice guest" {
					t.Fatal("created role missing")
				}
			} else {
				msg := h.send("guest", commandSub("rename", guestTestOldName("1"), guestTestNewName("New")))
				if msg == "" || strings.Contains(msg, "Renamed guest") {
					t.Fatalf("unexpected response %q", msg)
				}
				if h.roles["1"] != "New guest" {
					t.Fatal("role edit missing")
				}
			}
		})
	}
	t.Run("corrupt", func(t *testing.T) {
		h := newCommandHarness(t)
		if err := os.WriteFile(filepath.Join(h.data.Players.filePath, "playerData.json"), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		h.expect(guestTestCreate(h, "Alice", 1), "unexpected end")
		if len(h.roles) != 0 {
			t.Fatal("role created with corrupt data")
		}
	})
}
