package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type options struct {
	source, db, zone, event string
}

type player struct {
	id, name        string
	skill           int
	signed, playing bool
}

func (p player) guest() bool { return strings.HasPrefix(p.id, "g") }

func (p player) rating() any {
	if p.skill == -1 {
		return nil
	}
	return min(99, max(0, p.skill))
}

type snapshot struct {
	options
	guild    string
	required bool
	players  []player
	files    [3]string
}

var discordID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

func validID(id string) bool {
	_, err := strconv.ParseUint(id, 10, 64)
	return err == nil && discordID.MatchString(id)
}

// Walk object keys before decoding values so repeated IDs cannot overwrite records.
func object(dec *json.Decoder, path string) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return fmt.Errorf("%s: expected object", path)
	}
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name := key.(string)
		field := path + "." + name
		if seen[name] {
			return fmt.Errorf("%s: duplicate key", field)
		}
		seen[name] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if len(raw) > 0 && raw[0] == '{' {
			if err := object(json.NewDecoder(bytes.NewReader(raw)), field); err != nil {
				return err
			}
		}
	}
	_, err = dec.Token()
	return err
}

func readObject(data []byte, file string) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: invalid UTF-8", file)
	}
	if string(bytes.TrimSpace(data)) == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := object(dec, "root"); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s: trailing JSON", file)
	}
	var result map[string]json.RawMessage
	return result, json.Unmarshal(data, &result)
}

func field(fields map[string]json.RawMessage, key string, value any) error {
	raw, ok := fields[key]
	if !ok || string(raw) == "null" {
		return fmt.Errorf("%s: required value missing", key)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

func load(opts options) (snapshot, error) {
	s := snapshot{options: opts, guild: filepath.Base(filepath.Clean(opts.source))}
	if !validID(s.guild) {
		return s, fmt.Errorf("-source must be a single numeric guild directory")
	}
	if _, err := time.LoadLocation(opts.zone); err != nil || opts.zone == "" || opts.zone == "Local" {
		return s, fmt.Errorf("invalid IANA time zone %q", opts.zone)
	}
	if opts.event != "" && !validID(opts.event) {
		return s, fmt.Errorf("invalid -event ID")
	}
	var objects [3]map[string]json.RawMessage
	for i, file := range []string{"settings.json", "playerData.json", "playingList.json"} {
		if file == "playingList.json" && opts.event == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(opts.source, file))
		if err != nil {
			return s, err
		}
		s.files[i] = string(data)
		objects[i], err = readObject(data, file)
		if err != nil {
			return s, err
		}
	}
	settings, players, playing := objects[0], objects[1], objects[2]
	if settings != nil {
		if err := field(settings, "requireSignatures", &s.required); err != nil {
			return s, fmt.Errorf("settings.json: %w", err)
		}
		if len(settings) != 1 {
			return s, fmt.Errorf("settings.json: unexpected fields")
		}
	}
	for id, raw := range playing {
		if _, ok := players[id]; !ok {
			return s, fmt.Errorf("playingList.json: orphan ID %q", id)
		}
		var entry map[string]json.RawMessage
		if json.Unmarshal(raw, &entry) != nil || entry == nil || len(entry) != 0 {
			return s, fmt.Errorf("playingList.json: %s: expected empty object", id)
		}
	}
	for id, raw := range players {
		if !validID(strings.TrimPrefix(id, "g")) {
			return s, fmt.Errorf("playerData.json: invalid ID %q", id)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return s, fmt.Errorf("playerData.json: %s: %w", id, err)
		}
		p := player{id: id}
		_, p.playing = playing[id]
		for key, value := range map[string]any{"name": &p.name, "skill": &p.skill, "signed": &p.signed} {
			if err := field(fields, key, value); err != nil {
				return s, fmt.Errorf("playerData.json: %s: %w", id, err)
			}
		}
		if len(fields) != 3 {
			return s, fmt.Errorf("playerData.json: %s: unexpected fields", id)
		}
		s.players = append(s.players, p)
	}
	slices.SortFunc(s.players, func(a, b player) int { return strings.Compare(a.id, b.id) })
	return s, nil
}
