package responder

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	dg "github.com/bwmarrin/discordgo"
)

type capturedResponse struct {
	path    string
	content string
}

type responseTransport struct {
	t         *testing.T
	allowed   map[string]bool
	responses []capturedResponse
	fail      bool
}

func (rt *responseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.Host != "discord.com" || !rt.allowed[req.URL.Path] {
		rt.t.Errorf("unexpected request: %s %s", req.Method, req.URL.String())
		return nil, errors.New("unexpected request")
	}
	var body dg.InteractionResponse
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		rt.t.Errorf("decode response: %v", err)
		return nil, err
	}
	if body.Type != dg.InteractionResponseChannelMessageWithSource || body.Data == nil {
		rt.t.Errorf("unexpected response payload: %+v", body)
		return nil, errors.New("unexpected payload")
	}
	rt.responses = append(rt.responses, capturedResponse{req.URL.Path, body.Data.Content})
	if rt.fail {
		rt.fail = false
		return nil, errors.New("simulated send failure")
	}
	return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
}

func newTestSession(t *testing.T) (*dg.Session, *responseTransport) {
	t.Helper()
	s, err := dg.New("Bot dummy")
	if err != nil {
		t.Fatal(err)
	}
	rt := &responseTransport{t: t, allowed: map[string]bool{}}
	s.Client = &http.Client{Transport: rt}
	return s, rt
}

func (rt *responseTransport) interaction(id, guild, channel, caller string) *dg.InteractionCreate {
	i := &dg.InteractionCreate{Interaction: &dg.Interaction{ID: id, Token: "token-" + id, GuildID: guild, ChannelID: channel, User: &dg.User{ID: caller}}}
	rt.allowed[fmt.Sprintf("/api/v9/interactions/%s/%s/callback", i.ID, i.Token)] = true
	return i
}

func requireContent(t *testing.T, rt *responseTransport, index int, want string) {
	t.Helper()
	if len(rt.responses) <= index {
		t.Fatalf("got %d requests, need response %d", len(rt.responses), index)
	}
	if got := rt.responses[index].content; got != want {
		t.Fatalf("response %d: got %q, want %q", index, got, want)
	}
}

func TestResponseBoundaryAndSplitChoices(t *testing.T) {
	cases := []struct{ name, message, first, rest string }{
		{"at_limit", strings.Repeat("a", 2000), strings.Repeat("a", 2000), ""},
		{"unbroken", strings.Repeat("b", 2001), strings.Repeat("b", maxSplitIndex) + continuePrompt, strings.Repeat("b", 2001-maxSplitIndex)},
		{"newline_preferred_over_later_space", strings.Repeat("c", minSplitIndex+5) + "\n" + strings.Repeat("d", 10) + " " + strings.Repeat("e", 200), strings.Repeat("c", minSplitIndex+5) + continuePrompt, strings.Repeat("d", 10) + " " + strings.Repeat("e", 200)},
		{"whitespace", strings.Repeat("f", minSplitIndex+8) + "\t" + strings.Repeat("g", 200), strings.Repeat("f", minSplitIndex+8) + continuePrompt, strings.Repeat("g", 200)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, rt := newTestSession(t)
			m := newResponseManager()
			i := rt.interaction("1", "guild", "channel", "user")
			if err := m.InteractionRespond(s, i, tc.message); err != nil {
				t.Fatal(err)
			}
			requireContent(t, rt, 0, tc.first)
			err := m.InteractionContinue(s, i)
			if tc.rest == "" {
				if !errors.Is(err, ErrNoResponseContinuation) {
					t.Fatalf("continuation: %v", err)
				}
				if len(rt.responses) != 1 {
					t.Fatalf("unexpected request count: %d", len(rt.responses))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			requireContent(t, rt, 1, tc.rest)
		})
	}
}

func TestMultibyteSplitCorruptsUTF8AtJSONEncoding(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	message := strings.Repeat("a", maxSplitIndex-1) + "é" + strings.Repeat("b", 100)
	if err := m.InteractionRespond(s, i, message); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 0, strings.Repeat("a", maxSplitIndex-1)+"�"+continuePrompt)
	if !utf8.ValidString(rt.responses[0].content) {
		t.Fatal("JSON output should contain replacement rune")
	}
	if err := m.InteractionContinue(s, i); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 1, "�"+strings.Repeat("b", 100))
}

func TestMultiplePagesContinuityAndExhaustion(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	message := strings.Repeat("abcdef", 1100)
	if err := m.InteractionRespond(s, i, message); err != nil {
		t.Fatal(err)
	}
	for {
		err := m.InteractionContinue(s, i)
		if errors.Is(err, ErrNoResponseContinuation) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(rt.responses) > 10 {
			t.Fatal("continuation did not exhaust")
		}
	}
	if len(rt.responses) < 3 {
		t.Fatalf("only %d pages", len(rt.responses))
	}
	var joined strings.Builder
	for n, response := range rt.responses {
		if len(response.content) > 2000 {
			t.Fatalf("page %d too long", n)
		}
		if n < len(rt.responses)-1 {
			if !strings.HasSuffix(response.content, continuePrompt) {
				t.Fatalf("page %d missing prompt", n)
			}
			joined.WriteString(strings.TrimSuffix(response.content, continuePrompt))
		} else {
			joined.WriteString(response.content)
		}
	}
	if joined.String() != message {
		t.Fatal("pages did not preserve message")
	}
	if err := m.InteractionContinue(s, i); !errors.Is(err, ErrNoResponseContinuation) {
		t.Fatalf("second exhaustion: %v", err)
	}
}

func TestGuildIsolationAndSharedCallersAndChannels(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	a := rt.interaction("1", "a", "channel-1", "user-1")
	b := rt.interaction("2", "b", "channel-2", "user-2")
	shared := rt.interaction("3", "a", "channel-3", "user-3")
	for _, x := range []struct {
		i    *dg.InteractionCreate
		text string
	}{{a, strings.Repeat("a", 2001)}, {b, strings.Repeat("b", 2001)}} {
		if err := m.InteractionRespond(s, x.i, x.text); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.InteractionContinue(s, shared); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 2, strings.Repeat("a", 2001-maxSplitIndex))
	if rt.responses[2].path != "/api/v9/interactions/3/token-3/callback" {
		t.Fatalf("wrong interaction endpoint: %s", rt.responses[2].path)
	}
	if err := m.InteractionContinue(s, a); !errors.Is(err, ErrNoResponseContinuation) {
		t.Fatalf("shared buffer not consumed: %v", err)
	}
	if err := m.InteractionContinue(s, b); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 3, strings.Repeat("b", 2001-maxSplitIndex))
}

func TestLongResponseOverwritesAndShortResponseRetainsBuffer(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	for _, msg := range []string{strings.Repeat("a", 2001), strings.Repeat("b", 2001), "short"} {
		if err := m.InteractionRespond(s, i, msg); err != nil {
			t.Fatal(err)
		}
	}
	requireContent(t, rt, 2, "short")
	if err := m.InteractionContinue(s, i); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 3, strings.Repeat("b", 2001-maxSplitIndex))
}

func TestInitialSendFailureDoesNotReplaceBuffer(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	if err := m.InteractionRespond(s, i, strings.Repeat("a", 2001)); err != nil {
		t.Fatal(err)
	}
	rt.fail = true
	if err := m.InteractionRespond(s, i, strings.Repeat("b", 2001)); err == nil {
		t.Fatal("expected send failure")
	}
	if err := m.InteractionContinue(s, i); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 2, strings.Repeat("a", 2001-maxSplitIndex))
}

func TestFailedContinuationLosesConsumedPage(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	if err := m.InteractionRespond(s, i, strings.Repeat("a", 5000)); err != nil {
		t.Fatal(err)
	}
	rt.fail = true
	if err := m.InteractionContinue(s, i); err == nil {
		t.Fatal("expected send failure")
	}
	if err := m.InteractionContinue(s, i); !errors.Is(err, ErrNoResponseContinuation) {
		t.Fatalf("expected consumed buffer, got %v", err)
	}
	if len(rt.responses) != 2 {
		t.Fatalf("unexpected request count: %d", len(rt.responses))
	}
}

func TestInteractionRespondf(t *testing.T) {
	s, rt := newTestSession(t)
	m := newResponseManager()
	i := rt.interaction("1", "g", "c", "u")
	if err := m.InteractionRespondf(s, i, "hello %s: %d", "world", 42); err != nil {
		t.Fatal(err)
	}
	requireContent(t, rt, 0, "hello world: 42")
}
