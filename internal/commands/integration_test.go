package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	dg "github.com/bwmarrin/discordgo"
	amap "github.com/philflip12/spikebot/pkg/atomic"
)

type commandTransport func(*http.Request) (*http.Response, error)

func (f commandTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type commandRequest struct {
	Method, Path, Query string
	Body                []byte
}
type commandHarness struct {
	t            *testing.T
	session      *dg.Session
	guild        string
	data         *serverData
	requests     []commandRequest
	responses    []dg.InteractionResponse
	members      []*dg.Member
	roles        map[string]string
	fail         func(commandRequest) bool
	nextRole     int
	activeGuild  string
	callbackPath string
}

var commandSequence atomic.Uint64

func newCommandHarness(t *testing.T) *commandHarness {
	t.Helper()
	oldServers, oldChannels, oldOptions := servers, channelMap, lastTeamsOptions
	servers = amap.NewAtomicMap[string, *serverData]()
	channelMap = map[string]struct{}{}
	t.Cleanup(func() { servers, channelMap, lastTeamsOptions = oldServers, oldChannels, oldOptions })
	guild := fmt.Sprintf("guild-%d", commandSequence.Add(1))
	SetServerIDs([]string{guild})
	SetChannelIDs([]string{"allowed", "other-allowed"})
	data := servers.Read(guild)
	root := t.TempDir()
	data.Players.filePath, data.Playing.filePath, data.Settings.filePath = root, root, root
	session, err := dg.New("Bot test-only")
	if err != nil {
		t.Fatal(err)
	}
	h := &commandHarness{t: t, session: session, guild: guild, data: data, roles: map[string]string{}}
	session.MaxRestRetries = 0
	session.Client = &http.Client{Transport: commandTransport(h.roundTrip)}
	return h
}

func (h *commandHarness) roundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
	}
	req := commandRequest{r.Method, r.URL.Path, r.URL.RawQuery, body}
	guildPath := "/api/v9/guilds/" + h.activeGuild
	validResource := req.Method == "POST" && req.Path == h.callbackPath && req.Query == ""
	if req.Method == "GET" {
		validResource = validResource || req.Path == guildPath+"/members" && req.Query == "limit=1000"
		memberID := strings.TrimPrefix(req.Path, guildPath+"/members/")
		validResource = validResource || memberID != req.Path && memberID != "" && !strings.Contains(memberID, "/") && req.Query == ""
	}
	if req.Method == "POST" && req.Path == guildPath+"/roles" && req.Query == "" {
		validResource = true
	}
	if req.Method == "PATCH" || req.Method == "DELETE" {
		roleID := strings.TrimPrefix(req.Path, guildPath+"/roles/")
		_, exists := h.roles[roleID]
		validResource = validResource || exists && req.Query == ""
	}
	if r.URL.Scheme != "https" || r.URL.Host != "discord.com" || !validResource {
		h.t.Errorf("unexpected outbound request: %s %s", req.Method, r.URL)
		return nil, fmt.Errorf("unexpected outbound request")
	}
	h.requests = append(h.requests, req)
	status, payload := http.StatusOK, any(map[string]any{})
	if h.fail != nil && h.fail(req) {
		status, payload = http.StatusForbidden, map[string]any{"message": "simulated failure", "code": 50013}
	} else {
		path := strings.TrimPrefix(req.Path, "/api/v9")
		switch {
		case req.Method == "POST" && strings.HasSuffix(path, "/callback"):
			var response dg.InteractionResponse
			if err := json.Unmarshal(body, &response); err != nil {
				h.t.Fatal(err)
			}
			h.responses = append(h.responses, response)
			status = http.StatusNoContent
		case req.Method == "GET" && strings.Contains(path, "/members/"):
			id := path[strings.LastIndex(path, "/")+1:]
			status = http.StatusNotFound
			for _, member := range h.members {
				if member.User.ID == id {
					payload, status = member, http.StatusOK
					break
				}
			}
		case req.Method == "GET" && strings.HasSuffix(path, "/members"):
			payload = h.members
			if h.members == nil {
				payload = []*dg.Member{}
			}
		case req.Method == "POST" && strings.HasSuffix(path, "/roles"):
			var params dg.RoleParams
			if err := json.Unmarshal(body, &params); err != nil {
				h.t.Fatal(err)
			}
			h.nextRole++
			id := fmt.Sprintf("%d", h.nextRole)
			h.roles[id] = params.Name
			payload = &dg.Role{ID: id, Name: params.Name}
		case (req.Method == "PATCH" || req.Method == "DELETE") && strings.Contains(path, "/roles/"):
			id := path[strings.LastIndex(path, "/")+1:]
			if req.Method == "DELETE" {
				delete(h.roles, id)
				status = http.StatusNoContent
			} else {
				var params dg.RoleParams
				if err := json.Unmarshal(body, &params); err != nil {
					h.t.Fatal(err)
				}
				h.roles[id] = params.Name
				payload = &dg.Role{ID: id, Name: params.Name}
			}
		default:
			h.t.Errorf("unexpected outbound request: %s %s", req.Method, req.Path)
			return nil, fmt.Errorf("unexpected outbound request")
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(encoded))), Request: r}, nil
}

func commandOption(name string, kind dg.ApplicationCommandOptionType, value any) *dg.ApplicationCommandInteractionDataOption {
	return &dg.ApplicationCommandInteractionDataOption{Name: name, Type: kind, Value: value}
}
func commandSub(name string, options ...*dg.ApplicationCommandInteractionDataOption) *dg.ApplicationCommandInteractionDataOption {
	return &dg.ApplicationCommandInteractionDataOption{Name: name, Type: dg.ApplicationCommandOptionSubCommand, Options: options}
}
func commandGroup(name string, sub *dg.ApplicationCommandInteractionDataOption) *dg.ApplicationCommandInteractionDataOption {
	return &dg.ApplicationCommandInteractionDataOption{Name: name, Type: dg.ApplicationCommandOptionSubCommandGroup, Options: []*dg.ApplicationCommandInteractionDataOption{sub}}
}
func memberOptions(ids ...string) []*dg.ApplicationCommandInteractionDataOption {
	options := make([]*dg.ApplicationCommandInteractionDataOption, len(ids))
	for index, id := range ids {
		options[index] = commandOption(fmt.Sprintf("name_%d", index+1), dg.ApplicationCommandOptionUser, id)
	}
	return options
}
func (h *commandHarness) send(name string, options ...*dg.ApplicationCommandInteractionDataOption) string {
	h.t.Helper()
	return h.sendAt(h.guild, "allowed", name, options...)
}
func (h *commandHarness) sendAt(guild, channel, name string, options ...*dg.ApplicationCommandInteractionDataOption) string {
	h.t.Helper()
	before := len(h.responses)
	interactionID := fmt.Sprint(commandSequence.Add(1))
	h.activeGuild = guild
	h.callbackPath = "/api/v9/interactions/" + interactionID + "/test-interaction/callback"
	raw, err := json.Marshal(map[string]any{"id": interactionID, "token": "test-interaction", "type": 2, "guild_id": guild, "channel_id": channel, "member": map[string]any{"user": map[string]string{"id": "ordinary-caller"}, "roles": []string{}, "permissions": "0"}, "data": map[string]any{"name": name, "options": options}})
	if err != nil {
		h.t.Fatal(err)
	}
	var interaction dg.InteractionCreate
	if err := json.Unmarshal(raw, &interaction); err != nil {
		h.t.Fatal(err)
	}
	OnInteractionCreate(h.session, &interaction)
	if len(h.responses) == before {
		return ""
	}
	if len(h.responses) != before+1 {
		h.t.Fatalf("got %d responses", len(h.responses)-before)
	}
	response := h.responses[before]
	if response.Type != dg.InteractionResponseChannelMessageWithSource || response.Data == nil {
		h.t.Fatalf("unexpected response: %+v", response)
	}
	if response.Data.Flags != 0 {
		h.t.Fatalf("unexpected ephemeral response: %+v", response.Data)
	}
	return response.Data.Content
}
func (h *commandHarness) expect(message string, fragments ...string) {
	h.t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(message, fragment) {
			h.t.Errorf("response %q missing %q", message, fragment)
		}
	}
}
func (h *commandHarness) addMember(id, nick, global, username string) {
	h.members = append(h.members, &dg.Member{Nick: nick, User: &dg.User{ID: id, GlobalName: global, Username: username}})
}
func (h *commandHarness) assertReload() {
	h.t.Helper()
	fresh := newServerData(h.guild)
	fresh.Players.filePath, fresh.Playing.filePath, fresh.Settings.filePath = h.data.Players.filePath, h.data.Playing.filePath, h.data.Settings.filePath
	players, err := h.data.GetPlayers()
	if err != nil {
		h.t.Fatal(err)
	}
	reloaded, err := fresh.GetPlayers()
	if err != nil {
		h.t.Fatal(err)
	}
	if !reflect.DeepEqual(players, reloaded) {
		h.t.Fatalf("players not persisted: %v != %v", players, reloaded)
	}
	settings, err := h.data.GetSettings()
	if err != nil {
		h.t.Fatal(err)
	}
	loadedSettings, err := fresh.GetSettings()
	if err != nil {
		h.t.Fatal(err)
	}
	if settings != loadedSettings {
		h.t.Fatal("settings not persisted")
	}
	if err := h.data.Playing.Load(); err != nil {
		h.t.Fatal(err)
	}
	if err := fresh.Playing.Load(); err != nil {
		h.t.Fatal(err)
	}
	if !reflect.DeepEqual(h.data.Playing.object, fresh.Playing.object) {
		h.t.Fatal("playing not persisted")
	}
}
func (h *commandHarness) player(id string) Player {
	h.t.Helper()
	player, found, err := h.data.GetPlayer(id)
	if err != nil || !found {
		h.t.Fatalf("player %q: found=%v error=%v", id, found, err)
	}
	return player
}
func (h *commandHarness) count(want int) {
	h.t.Helper()
	got, err := h.data.GetPlayingCount()
	if err != nil || got != want {
		h.t.Fatalf("playing count=%d error=%v want=%d", got, err, want)
	}
}
func (h *commandHarness) addGuild(id string) *serverData {
	data := newServerData(id)
	root := filepath.Join(h.t.TempDir(), id)
	data.Players.filePath, data.Playing.filePath, data.Settings.filePath = root, root, root
	servers.Write(id, data)
	lastTeamsOptions[id] = &teamsOptions{}
	return data
}

func TestCommandHarnessDispatch(t *testing.T) {
	h := newCommandHarness(t)
	if got := h.sendAt(h.guild, "blocked", "help"); got != "" || len(h.requests) != 0 {
		t.Fatal("disallowed channel must be ignored")
	}
	h.expect(h.sendAt("unknown", "allowed", "help"), "serverID not recognized: unknown")
	if got := h.send("unknown"); got != "" {
		t.Fatal("unknown command responded")
	}
	h.expect(h.send("help"), "Spike Command Options:", "playing", "skill")
	h.expect(h.send("continue"), "no response output to continue")
	h.expect(h.send("require_signatures", commandOption("require", dg.ApplicationCommandOptionBoolean, true)), "Signatures now required")
	if settings, err := h.data.GetSettings(); err != nil || !settings.RequireSignatures {
		t.Fatal("ordinary caller's setting was not saved", err)
	}
	h.assertReload()
}
