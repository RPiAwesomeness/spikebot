package main

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/philflip12/spikebot/internal/store"
)

func fixture(t *testing.T, scenario, id string) options {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	if err := store.WithSchema(path, true, nil); err != nil {
		t.Fatal(err)
	}
	return options{source: filepath.Join("..", "..", "testdata", "legacy", scenario, "90000000000000000"+id), db: path, zone: "America/New_York", event: "700000000000000001"}
}

func query(t *testing.T, path, statement string) int {
	t.Helper()
	var value int
	err := store.WithSchema(path, false, func(tx *sql.Tx) error { return tx.QueryRow(statement).Scan(&value) })
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestFixtures(t *testing.T) {
	for _, id := range []string{"1", "2"} {
		t.Run(id, func(t *testing.T) {
			opts := fixture(t, "valid", id)
			if id == "2" {
				opts.event = ""
			}
			p, err := preview(opts)
			if err != nil {
				t.Fatal(err)
			}
			if p.retry || query(t, opts.db, "SELECT count(*) FROM guild_settings") != 0 {
				t.Fatal("preview changed destination")
			}
			if err := p.apply(); err != nil {
				t.Fatal(err)
			}
			retry, err := preview(opts)
			if err != nil || !retry.retry {
				t.Fatal("reopen", err)
			}
			if err := retry.apply(); err != nil {
				t.Fatal(err)
			}
			again, err := preview(opts)
			if err != nil || !slices.Equal(again.roster, retry.roster) {
				t.Fatal("retry changed IDs", err)
			}
			counts := map[string]int{"players": 6, "attendance": 4, "waivers": 4, "playing_sessions": 1, "players WHERE skill IS NULL": 1, "players WHERE discord_user_id IS NULL": 1}
			if id == "2" {
				counts["players"] = 2
				counts["attendance"] = 0
				counts["waivers"] = 0
				counts["playing_sessions"] = 0
			}
			for table, want := range counts {
				if got := query(t, opts.db, "SELECT count(*) FROM "+table); got != want {
					t.Errorf("%s got %d want %d", table, got, want)
				}
			}
			if id == "1" {
				if query(t, opts.db, "SELECT count(*) FROM player_signatures WHERE signed_at=0") != 4 {
					t.Fatal("missing undated signatures")
				}
				if query(t, opts.db, "SELECT count(*) FROM players WHERE name='Zoë O’Neil' AND skill=99") != 1 {
					t.Fatal("missing Unicode name")
				}
				opts.event = "700000000000000002"
				if _, err := preview(opts); err == nil {
					t.Fatal("accepted changed event")
				}
				opts.source = filepath.Join(filepath.Dir(opts.source), "900000000000000002")
				opts.event = ""
				if _, err := preview(opts); err == nil || !strings.Contains(err.Error(), "already contains guild") {
					t.Fatal("accepted second guild", err)
				}
			}
		})
	}
}

func TestInvalid(t *testing.T) {
	for _, tc := range []struct{ scenario, id, reason string }{{"orphan", "3", "800000000000000008"}, {"malformed", "4", "skill"}} {
		opts := fixture(t, tc.scenario, tc.id)
		if _, err := preview(opts); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Fatal(err)
		}
		if query(t, opts.db, "SELECT count(*) FROM guild_settings") != 0 {
			t.Fatal("unexpected writes")
		}
	}
	opts := fixture(t, "valid", "1")
	opts.source = filepath.Dir(opts.source)
	if _, err := preview(opts); err == nil {
		t.Fatal("parent directory")
	}
}

func TestImportWithoutEvent(t *testing.T) {
	opts := fixture(t, "valid", "1")
	opts.event = ""
	p, err := preview(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.plain(), "playing list skipped") {
		t.Fatal("missing warning")
	}
	if err := p.apply(); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"players": 6, "waivers": 4, "playing_sessions": 0, "attendance": 0} {
		if got := query(t, opts.db, "SELECT count(*) FROM "+table); got != want {
			t.Errorf("%s: got %d, want %d", table, got, want)
		}
	}
	retry, err := preview(opts)
	if err != nil || !retry.retry {
		t.Fatal("expected exact retry", err)
	}
}

func TestChangesAndRollback(t *testing.T) {
	opts := fixture(t, "valid", "1")
	src := filepath.Join(t.TempDir(), "900000000000000001")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"settings.json", "playerData.json", "playingList.json"} {
		data, err := os.ReadFile(filepath.Join(opts.source, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts.source = src
	p, err := preview(opts)
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(src, "settings.json")
	if err := os.WriteFile(settings, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.apply(); err == nil {
		t.Fatal("accepted changed source")
	}
	p, err = preview(opts)
	if err != nil || p.required {
		t.Fatal("null settings", err)
	}
	if err := store.WithSchema(opts.db, false, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE UNIQUE INDEX fail_second_player ON players(guild_id)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.apply(); err == nil {
		t.Fatal("expected insert failure")
	}
	if query(t, opts.db, "SELECT count(*) FROM guild_settings") != 0 {
		t.Fatal("partial import")
	}
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := preview(opts); err == nil {
		t.Fatal("accepted missing settings")
	}
}

func TestReview(t *testing.T) {
	p, err := preview(fixture(t, "valid", "1"))
	if err != nil {
		t.Fatal(err)
	}
	m := review{plan: p, seen: map[string]bool{}}
	send := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(review)
		if lipgloss.Width(m.View()) > m.width || lipgloss.Height(m.View()) > m.height {
			t.Fatalf("overflow %dx%d: %s", m.width, m.height, m.View())
		}
	}
	key := func(k string) { send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	send(tea.WindowSizeMsg{Width: 40, Height: 14})
	key("a")
	if m.confirm {
		t.Fatal("early approval")
	}
	send(tea.KeyMsg{Type: tea.KeyDown})
	send(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "Zoë O’Neil") {
		t.Fatal(m.View())
	}
	send(tea.KeyMsg{Type: tea.KeyEsc})
	send(tea.WindowSizeMsg{Width: 90, Height: 14})
	send(tea.KeyMsg{Type: tea.KeyRight})
	key("a")
	if !m.confirm || m.approved {
		t.Fatal("missing confirmation")
	}
	send(tea.KeyMsg{Type: tea.KeyEsc})
	key("a")
	key("y")
	if !m.approved {
		t.Fatal("approval failed")
	}
}

func TestRedirectedPreview(t *testing.T) {
	opts := fixture(t, "valid", "1")
	cmd := exec.Command(os.Args[0], "-test.run=TestPreviewChild")
	cmd.Env = append(os.Environ(), "SPIKEBOT_IMPORT_DB="+opts.db)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(data))
	}
	for _, name := range []string{"Alex", "Zoë O’Neil", "Sam", "Renée", "Jo", "Avery", "Preview only"} {
		if !strings.Contains(string(data), name) {
			t.Fatal(string(data))
		}
	}
	if query(t, opts.db, "SELECT count(*) FROM players") != 0 {
		t.Fatal("redirected writes")
	}
}

func TestPreviewChild(t *testing.T) {
	if path := os.Getenv("SPIKEBOT_IMPORT_DB"); path != "" {
		err := run(options{source: "../../testdata/legacy/valid/900000000000000001", db: path, zone: "UTC", event: "700000000000000001"})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDestinationChanged(t *testing.T) {
	opts := fixture(t, "valid", "1")
	first, err := preview(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.apply(); err != nil {
		t.Fatal(err)
	}
	if err := first.apply(); err == nil {
		t.Fatal("accepted a destination that changed during review")
	}
	retry, err := preview(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WithSchema(opts.db, false, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE players SET skill=10 WHERE legacy_player_id='800000000000000001'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := retry.apply(); err == nil {
		t.Fatal("accepted changed skill")
	}
	if query(t, opts.db, "SELECT skill FROM players WHERE legacy_player_id='800000000000000001'") != 10 {
		t.Fatal("overwrote changed skill")
	}
}

func TestSourceValidation(t *testing.T) {
	opts := fixture(t, "valid", "2")
	opts.zone = "invalid/timezone"
	if _, err := load(opts); err == nil {
		t.Fatal("invalid time zone accepted")
	}
	for _, input := range []string{`{"1":{},"1":{}}`, `{"1":{"skill":1,"skill":2}}`, `{}{}`, `[]`} {
		if _, err := readObject([]byte(input), "playerData.json"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
	p := player{name: "Renée\x1b[31m", skill: 101}
	if strings.Contains(p.detail(), "\x1b") || !strings.Contains(p.detail(), "101 → 99") {
		t.Fatal(p.detail())
	}
}

func TestCancel(t *testing.T) {
	for _, key := range []tea.KeyMsg{{Type: tea.KeyCtrlC}, {Type: tea.KeyRunes, Runes: []rune("q")}} {
		m := review{width: 80, height: 20, confirm: true}
		next, cmd := m.Update(key)
		if next.(review).approved || cmd == nil {
			t.Fatal("cancellation failed")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("expected quit")
		}
	}
}
