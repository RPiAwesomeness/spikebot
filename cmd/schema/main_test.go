package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	tg "turso.tech/database/tursogo"
)

func testDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	connector, err := tg.NewConnector(path)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	if err := initialize(path); err != nil {
		t.Fatal(err)
	}
	db := testDB(t, path)
	exec := func(statement string) {
		t.Helper()
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	check := func(query string, expected any) {
		t.Helper()
		var value any
		if err := db.QueryRow(query).Scan(&value); err != nil || value != expected {
			t.Fatalf("%s: got %v, want %v, error %v", query, value, expected, err)
		}
	}
	exec("INSERT INTO guild_settings (guild_id, time_zone) VALUES ('a','UTC'), ('b','UTC')")
	exec("INSERT INTO players (guild_id, roster_id, name, legacy_player_id) VALUES ('a','p','Sam','g123')")
	exec("INSERT INTO players (guild_id, roster_id, name, skill, discord_user_id) VALUES ('a','q','Sam',0,'42'), ('b','q','Sam',99,'42')")
	exec("INSERT INTO playing_sessions VALUES ('a','first'), ('a','next'), ('b','first')")
	exec("INSERT INTO attendance VALUES ('a','first','p')")
	exec("INSERT INTO waiver_overrides VALUES ('a','first','p','5',100,'review')")
	signature := "SELECT signed_at FROM player_signatures WHERE guild_id='a' AND roster_id='p'"
	check(signature, nil)
	check("SELECT skill FROM players WHERE roster_id='p'", nil)
	exec("INSERT INTO waivers VALUES ('a','p',0)")
	check(signature, int64(0))
	exec("INSERT INTO waivers VALUES ('a','p',200), ('a','p',150)")
	check(signature, int64(200))
	for _, invalid := range []string{
		"UPDATE players SET skill=-1", "UPDATE players SET skill=100", "UPDATE players SET skill=1.5",
		"UPDATE guild_settings SET require_signatures=2",
		"UPDATE players SET discord_user_id='42' WHERE roster_id='p'",
		"UPDATE players SET legacy_player_id='g123' WHERE roster_id='q'",
		"INSERT INTO attendance VALUES ('b','first','p')",
		"INSERT INTO attendance VALUES ('a','missing','p')",
		"INSERT INTO waivers VALUES ('a','p',200)",
		"INSERT INTO waivers VALUES ('a','p',-1)",
		"INSERT INTO waiver_overrides VALUES ('a','next','p','5',100,'  ')",
	} {
		if _, err := db.Exec(invalid); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	exec("UPDATE players SET guest_confirmed_at=100 WHERE roster_id='p'")
	exec("UPDATE players SET discord_user_id='43' WHERE roster_id='p'")
	check("SELECT count(*) FROM attendance WHERE discord_event_id='next'", int64(0))
	exec("DELETE FROM attendance WHERE roster_id='p'")
	check("SELECT count(*) FROM waiver_overrides", int64(1))
	exec("INSERT INTO attendance VALUES ('a','first','p')")
	exec("BEGIN")
	exec("UPDATE players SET archived_at=300 WHERE roster_id='p'")
	exec("DELETE FROM attendance WHERE guild_id='a' AND roster_id='p'")
	exec("COMMIT")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := initialize(path); err != nil {
		t.Fatal(err)
	}
	db = testDB(t, path)
	check("SELECT count(*) FROM attendance", int64(0))
	check("SELECT count(*) FROM waivers", int64(3))
	check("SELECT count(*) FROM waiver_overrides", int64(1))
	check("SELECT legacy_player_id FROM players WHERE discord_user_id='43'", "g123")
	check(signature, int64(200))
}

func TestRollback(t *testing.T) {
	for _, ddl := range []string{"CREATE TABLE players (id TEXT)", "CREATE VIEW player_signatures AS SELECT 0"} {
		path := filepath.Join(t.TempDir(), "test.db")
		db := testDB(t, path)
		if _, err := db.Exec(ddl); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := initialize(path); err == nil {
			t.Fatal("accepted", ddl)
		}
		db = testDB(t, path)
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='guild_settings'").Scan(&count); err != nil || count != 0 {
			t.Fatalf("rollback failed: count=%d err=%v", count, err)
		}
	}
}
