package main

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"

	"slices"

	"github.com/philflip12/spikebot/internal/store"
)

type plan struct {
	snapshot
	roster []string
	retry  bool
}

func preview(opts options) (plan, error) {
	s, err := load(opts)
	if err != nil {
		return plan{}, err
	}
	p := plan{snapshot: s}
	err = store.WithSchema(opts.db, false, func(tx *sql.Tx) error {
		p.roster, p.retry, err = inspect(tx, s)
		return err
	})
	return p, err
}

// Compare all persisted facts, including extra rows that a join could hide.
func inspect(tx *sql.Tx, s snapshot) ([]string, bool, error) {
	var guild, zone string
	var required bool
	err := tx.QueryRow("SELECT guild_id, time_zone, require_signatures FROM guild_settings WHERE guild_id <> ? LIMIT 1", s.guild).Scan(&guild, &zone, &required)
	if err == nil {
		return nil, false, fmt.Errorf("destination already contains guild %s", guild)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	err = tx.QueryRow("SELECT time_zone, require_signatures FROM guild_settings WHERE guild_id = ?", s.guild).Scan(&zone, &required)
	existing := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	if existing && (zone != s.zone || required != s.required) {
		return nil, false, errors.New("conflicting guild settings")
	}
	counts := map[string]int{"players": 0, "playing_sessions": 0, "waivers": 0, "attendance": 0, "waiver_overrides": 0}
	if existing {
		counts["players"] = len(s.players)
		if s.event != "" {
			counts["playing_sessions"] = 1
		}
		for _, p := range s.players {
			if p.playing {
				counts["attendance"]++
			}
			if p.signed {
				counts["waivers"]++
			}
		}
	}
	for table, want := range counts {
		var actual int
		if err := tx.QueryRow("SELECT count(*) FROM " + table).Scan(&actual); err != nil {
			return nil, false, err
		}
		if actual != want {
			return nil, false, fmt.Errorf("conflicting %s: found %d rows, expected %d", table, actual, want)
		}
	}
	if !existing {
		return nil, false, nil
	}
	if s.event != "" {
		var event string
		if err := tx.QueryRow("SELECT discord_event_id FROM playing_sessions WHERE guild_id=?", s.guild).Scan(&event); err != nil {
			return nil, false, err
		}
		if event != s.event {
			return nil, false, errors.New("conflicting target event")
		}
	}
	roster := make([]string, len(s.players))
	for i, p := range s.players {
		var name string
		var discord sql.NullString
		var skill sql.NullInt64
		var signed, playing bool
		err := tx.QueryRow(`SELECT p.roster_id, p.name, p.discord_user_id, p.skill,
    EXISTS (SELECT 1 FROM waivers w WHERE w.guild_id=p.guild_id AND w.roster_id=p.roster_id AND w.signed_at=0),
    EXISTS (SELECT 1 FROM attendance a WHERE a.guild_id=p.guild_id AND a.roster_id=p.roster_id AND a.discord_event_id=?)
    FROM players p WHERE p.guild_id=? AND p.legacy_player_id=? AND p.archived_at IS NULL AND p.guest_confirmed_at IS NULL`,
			s.event, s.guild, p.id).Scan(&roster[i], &name, &discord, &skill, &signed, &playing)
		if err != nil {
			return nil, false, fmt.Errorf("verify player %s: %w", p.id, err)
		}
		if name != p.name || discord.Valid == p.guest() || (discord.Valid && discord.String != p.id) ||
			skill.Valid != (p.rating() != nil) || (skill.Valid && int(skill.Int64) != p.rating()) ||
			signed != p.signed || playing != p.playing {
			return nil, false, fmt.Errorf("conflicting player %s", p.id)
		}
	}
	return roster, true, nil
}

func (p plan) apply() error {
	current, err := load(p.options)
	if err != nil {
		return err
	}
	if current.files != p.files {
		return errors.New("source files changed during review")
	}
	return store.WithSchema(p.db, false, func(tx *sql.Tx) error {
		roster, retry, err := inspect(tx, p.snapshot)
		if err != nil {
			return err
		}
		if retry != p.retry || !slices.Equal(roster, p.roster) {
			return errors.New("destination changed during review")
		}
		if retry {
			return nil
		}
		if _, err := tx.Exec("INSERT INTO guild_settings VALUES (?,?,?)", p.guild, p.zone, p.required); err != nil {
			return err
		}
		if p.event != "" {
			if _, err := tx.Exec("INSERT INTO playing_sessions VALUES (?,?)", p.guild, p.event); err != nil {
				return err
			}
		}
		for _, player := range p.players {
			id := rand.Text()
			var discord any
			if !player.guest() {
				discord = player.id
			}
			if _, err := tx.Exec("INSERT INTO players (guild_id,roster_id,name,skill,discord_user_id,legacy_player_id) VALUES (?,?,?,?,?,?)", p.guild, id, player.name, player.rating(), discord, player.id); err != nil {
				return fmt.Errorf("insert player %s: %w", player.id, err)
			}
			if player.signed {
				if _, err := tx.Exec("INSERT INTO waivers VALUES (?,?,0)", p.guild, id); err != nil {
					return err
				}
			}
			if player.playing {
				if _, err := tx.Exec("INSERT INTO attendance VALUES (?,?,?)", p.guild, p.event, id); err != nil {
					return err
				}
			}
		}
		_, _, err = inspect(tx, p.snapshot)
		return err
	})
}
