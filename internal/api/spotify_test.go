package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/upstream"
)

// connectSpotify logs in directly, without the browser's detour.
func (e *env) connectSpotify() {
	e.t.Helper()
	u, err := e.srv.cfg.Spotify.StartLogin()
	if err != nil {
		e.t.Fatal(err)
	}
	q := e.spotify.Approve(u)
	if err := e.srv.cfg.Spotify.FinishLogin(e.t.Context(), q.Get("state"), q.Get("code")); err != nil {
		e.t.Fatal(err)
	}
}

// obey answers every command with events that confirm it.
func (e *env) obey() {
	e.soloist.reply = func(cmd upstream.Command) {
		pb := playing(50)
		if v, ok := cmd.Args["volume"].(int); ok {
			pb.Volume = v
		}
		if uri, ok := cmd.Args["uri"].(string); ok {
			pb.Context = &bus.Track{URI: uri}
		}
		for _, ev := range []bus.Event{
			{Kind: bus.KindCommandResult, Command: cmd.Name},
			{Kind: bus.KindTrackChanged, Playback: pb},
			{Kind: bus.KindPlaybackChanged, Playback: &bus.Playback{Status: "paused", Options: bus.Options{Shuffle: true, Repeat: "track"}}},
			{Kind: bus.KindQueueChanged, Queue: &bus.Queue{}},
		} {
			_ = e.bus.Publish(e.t.Context(), ev)
		}
	}
}

func (e *env) intent(text, scopes string) *httptest.ResponseRecorder {
	e.t.Helper()
	body, _ := json.Marshal(map[string]string{"text": text})
	return e.do("POST", "/api/v1/intent", string(body), bearer(e.token(scopes)))
}

func TestConnectSpotify(t *testing.T) {
	e := newEnv(t)
	admin := bearer(e.token("admin"))
	e.want(e.do("GET", "/api/v1/search?q=x", "", bearer(e.token("search"))), 503, "search_not_connected")

	start := func() string {
		t.Helper()
		w := e.do("POST", "/api/v1/admin/spotify/login", "", admin, header("Host", "localhost:8443"))
		e.want(w, 200, "")
		var dto struct{ URL string }
		if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
			t.Fatal(err)
		}
		return e.spotify.Approve(dto.URL).Encode()
	}
	// The browser arrives from spotify.com, at the IP, without a cookie.
	back := func(query string) *httptest.ResponseRecorder {
		return e.do("GET", "/oauth/callback?"+query, "", header("Host", "127.0.0.1:8443"), header("Sec-Fetch-Site", "cross-site"))
	}
	first := start()
	e.want(back("code=stolen&state=guess"), 400, "bad_state")
	w := back(first)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://localhost:8443/#/settings/connected" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	e.want(back(first), 400, "bad_state")
	e.want(e.do("GET", "/api/v1/search?q=x", "", bearer(e.token("search"))), 200, "")
	if w := e.do("GET", "/api/v1/status", "", bearer(e.token("read"))); !strings.Contains(w.Body.String(), `"connected":true,"reconnect_by":"20`) {
		t.Fatalf("status = %s", w.Body)
	}

	// Connecting again is audited too, although it is a GET within the hour,
	// and names the person who started it.
	back(start())
	entries, err := e.store.Audit(t.Context(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	connects := 0
	for _, a := range entries {
		if a.Action == "spotify.connect" && a.Result == "ok" && a.Actor == "test" {
			connects++
		}
		if strings.Contains(a.ArgsJSON+a.Target, "code-") {
			t.Fatal("OAuth code in the audit log")
		}
	}
	if connects != 2 {
		t.Fatalf("%d connects audited", connects)
	}

	declined := start()
	declined = "error=access_denied&" + declined[strings.Index(declined, "state="):]
	if w := back(declined); w.Header().Get("Location") != "https://localhost:8443/#/settings/failed" {
		t.Fatalf("declined: %d %v", w.Code, w.Header())
	}
	if !e.audited("spotify.connect", "spotify_denied") {
		t.Fatal("refusal not audited")
	}

	e.want(e.do("DELETE", "/api/v1/admin/spotify", "", admin), 204, "")
	e.want(e.do("GET", "/api/v1/search?q=x", "", bearer(e.token("search"))), 503, "search_not_connected")
}

func TestSpotifyPauseReachesTheClient(t *testing.T) {
	e := newEnv(t)
	e.connectSpotify()
	e.spotify.Override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	w := e.do("GET", "/api/v1/search?q=x", "", bearer(e.token("search")))
	e.want(w, 429, "rate_limited")
	if w.Header().Get("Retry-After") != "7" {
		t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
	}
	e.clock.Advance(7 * time.Second)
	e.spotify.Override = func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	e.want(e.do("GET", "/api/v1/search?q=x", "", bearer(e.token("search"))), 502, "spotify_unavailable")
}

func TestIntentRunsCommands(t *testing.T) {
	for text, want := range map[string]upstream.Command{
		"play":                upstream.Play(""),
		"pause":               upstream.Pause(),
		"next":                upstream.SkipNext(),
		"back":                upstream.SkipPrev(),
		"shuffle on":          upstream.SetShuffle(true),
		"repeat track":        upstream.SetRepeatTrack(true),
		"repeat off":          upstream.SetRepeatContext(false),
		"volume 30":           upstream.SetVolume(30),
		"volume up":           upstream.SetVolume(60),
		"volume down":         upstream.SetVolume(40),
		"play best album":     upstream.Play("spotify:album:best"),
		"queue first track":   upstream.AddToQueue("spotify:track:one"),
		"play playlist a mix": upstream.Play("spotify:playlist:p"),
	} {
		t.Run(text, func(t *testing.T) {
			e := newEnv(t)
			e.connectSpotify()
			e.obey()
			w := e.intent(text, "control,volume,search")
			e.want(w, 202, "")
			got, _ := json.Marshal(e.soloist.sent)
			expect, _ := json.Marshal([]upstream.Command{want})
			if string(got) != string(expect) {
				t.Fatalf("sent %s, want %s", got, expect)
			}
			if !e.audited("intent", "ok") {
				t.Fatal("not audited")
			}
		})
	}
}

func TestIntentAnswers(t *testing.T) {
	e := newEnv(t)
	e.connectSpotify()
	w := e.intent("what's playing?", "read")
	if e.want(w, 200, ""); !strings.Contains(w.Body.String(), "Example Track") {
		t.Fatalf("now = %s", w.Body)
	}
	w = e.intent("first track", "search")
	if e.want(w, 200, ""); !strings.Contains(w.Body.String(), `"results":{"best":{"uri":"spotify:album:best"`) {
		t.Fatalf("search = %s", w.Body)
	}
	e.spotify.Override = func(w http.ResponseWriter, _ *http.Request) bool {
		_, _ = w.Write([]byte(`{"tracks":{"items":[]}}`))
		return true
	}
	e.want(e.intent("play nothing at all", "control,search"), 404, "no_match")
	if e.soloist.count() != 0 {
		t.Fatal("reached Soloist")
	}
}

// Text must not get past anything the command endpoint enforces.
func TestIntentObeysScopesAndLimits(t *testing.T) {
	e := newEnv(t)
	e.connectSpotify()
	for text, scopes := range map[string][]string{
		"pause":           {"control"},
		"volume 30":       {"volume"},
		"what's playing":  {"read"},
		"some song":       {"search"},
		"play some song":  {"control", "search"},
		"queue some song": {"control", "search"},
	} {
		for _, missing := range scopes {
			others := slices.DeleteFunc(strings.Split(allScopes, ","), func(s string) bool { return s == missing })
			e.want(e.intent(text, strings.Join(others, ",")), 403, "forbidden")
		}
	}
	if n := len(e.spotify.Searches()); n != 0 {
		t.Fatalf("%d refused searches reached Spotify", n)
	}
	e.want(e.intent("volume 81", allScopes), 403, "volume_limit")
	e.want(e.intent("volume 75", "volume"), 403, "volume_step")
	e.want(e.intent("volume 300", "volume"), 400, "bad_request")
	e.want(e.intent("volume -5", "volume"), 400, "bad_request")
	e.want(e.intent(strings.Repeat("x", maxQuery+1), allScopes), 400, "bad_request")
	e.want(e.intent("  ", allScopes), 400, "bad_request")

	// Above the ceiling, because a Spotify app turned it up.
	e.state.Apply(bus.Event{Kind: bus.KindPlaybackState, Playback: playing(90)})
	e.want(e.intent("volume up", allScopes), 403, "volume_limit")
	if e.soloist.count() != 0 {
		t.Fatal("a refused command reached Soloist")
	}
	e.obey()
	e.state.Apply(bus.Event{Kind: bus.KindPlaybackState, Playback: playing(75)})
	e.want(e.intent("volume up", "volume"), 202, "")
	if v := e.soloist.sent[0].Args["volume"]; v != 80 {
		t.Fatalf("volume up from 75 = %v", v)
	}

	// The budgets are those of /commands and /search.
	for _, tt := range []struct{ text, scopes, class string }{
		{"pause", "control", classControl},
		{"volume 10", "volume", classVolume},
		{"what's playing", "read", classRead},
		{"some song", "search", classSearch},
		{"play some song", "control,search", classSearch},
		{"play some song", "control,search", classControl},
	} {
		secret := e.token(tt.scopes)
		id, err := e.auth.Bearer(t.Context(), secret)
		if err != nil {
			t.Fatal(err)
		}
		for e.srv.charge(&call{id: id}, tt.class) == nil { // drain the budget
		}
		e.want(e.do("POST", "/api/v1/intent", `{"text":"`+tt.text+`"}`, bearer(secret)), 429, "rate_limited")
	}
	if !e.audited("intent", "rate_limited") || !e.audited("intent", "forbidden") {
		t.Fatal("refusals not audited")
	}
}
