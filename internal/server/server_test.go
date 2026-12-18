package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/app"
	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

type fakeEngine struct {
	installed     bool
	version       string
	latestVersion string
	compatOK      bool
	compatDetail  string
	compatUnknown bool
	appliedIDs    []int
	logs          []string
	started       bool
	startArgs     []string
	stopped       bool
	pinned        bool
	env           *fakeEnv
}

func (f *fakeEngine) ID() string      { return "slssteam" }
func (f *fakeEngine) Name() string    { return "SLSsteam" }
func (f *fakeEngine) License() string { return "AGPL-3.0" }
func (f *fakeEngine) Installed() bool { return f.installed }
func (f *fakeEngine) Install(context.Context) error {
	f.installed = true
	f.version = f.latestVersion
	return nil
}
func (f *fakeEngine) Uninstall(context.Context) error {
	f.installed = false
	f.version = ""
	return nil
}
func (f *fakeEngine) Apply(_ context.Context, ids []int) error {
	cp := make([]int, len(ids))
	copy(cp, ids)
	f.appliedIDs = cp
	return nil
}
func (f *fakeEngine) LatestVersion(context.Context) (string, error) { return f.latestVersion, nil }
func (f *fakeEngine) InstalledVersion() string                      { return f.version }
func (f *fakeEngine) Compatible(context.Context) (*bool, string) {
	if !f.installed {
		no := false
		return &no, "SLSsteam no está instalado"
	}
	if f.compatUnknown {
		return nil, "no se pudo comprobar"
	}
	ok := f.compatOK
	return &ok, f.compatDetail
}
func (f *fakeEngine) StartSteam(_ context.Context, args ...string) error {
	f.started = true
	f.startArgs = append([]string(nil), args...)
	if f.env != nil {
		f.env.running = true
		f.env.engineLoaded = true
	}
	return nil
}
func (f *fakeEngine) StopSteam(context.Context) error {
	f.stopped = true
	if f.env != nil {
		f.env.running = false
		f.env.engineLoaded = false
	}
	return nil
}
func (f *fakeEngine) LogTail(n int) []string {
	if len(f.logs) > n {
		return f.logs[len(f.logs)-n:]
	}
	return f.logs
}
func (f *fakeEngine) PinSupportedClient(context.Context) error {
	f.pinned = true
	if f.env != nil {
		f.env.build = "1797451042"
		f.env.frozen = true
	}
	return nil
}

type fakeEnv struct {
	root         string
	build        string
	games        []steam.InstalledGame
	running      bool
	engineLoaded bool
	frozen       bool
	openedGame   int
	resolvedName map[int]string
}

func (e *fakeEnv) DiscoverSteamRoot() string                   { return e.root }
func (e *fakeEnv) BuildVersion(string) string                  { return e.build }
func (e *fakeEnv) InstalledGames(string) []steam.InstalledGame { return e.games }
func (e *fakeEnv) IsSteamRunning() bool                        { return e.running }
func (e *fakeEnv) IsEngineLoaded(string) bool                  { return e.engineLoaded }
func (e *fakeEnv) OpenGame(id int) error                       { e.openedGame = id; return nil }
func (e *fakeEnv) IsFrozen(string) bool                        { return e.frozen }
func (e *fakeEnv) SetFreeze(_, _ string, enabled bool) error   { e.frozen = enabled; return nil }
func (e *fakeEnv) ResolveAppName(_ context.Context, id int) string {
	return e.resolvedName[id]
}

func newTestServer(t *testing.T) (http.Handler, *fakeEngine, *fakeEnv) {
	t.Helper()
	env := &fakeEnv{
		root:  "/fake/steam",
		build: "1799000000",
		games: []steam.InstalledGame{
			{AppID: 1422450, Name: "Deadlock", StateFlags: 4, Installed: true},
		},
		resolvedName: map[int]string{
			413150: "Stardew Valley",
		},
	}
	eng := &fakeEngine{
		installed:     false,
		latestVersion: "20261217170016",
		compatOK:      true,
		compatDetail:  "compatible con tu versión de Steam",
		logs:          []string{"line 1", "SLSsteam initialized"},
		env:           env,
	}
	a, err := app.NewWithDeps("linux", t.TempDir(), eng, env)
	if err != nil {
		t.Fatalf("NewWithDeps error: %v", err)
	}
	return NewHandler(a), eng, env
}

func doJSON(t *testing.T, h http.Handler, method, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Host = "127.0.0.1:8123"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeStatus(t *testing.T, rec *httptest.ResponseRecorder) app.Status {
	t.Helper()
	var st app.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("failed to decode Status JSON (%q): %v", rec.Body.String(), err)
	}
	return st
}

func TestAPILifecycle(t *testing.T) {
	h, eng, env := newTestServer(t)

	// 1. GET /api/status before install
	rec := doJSON(t, h, http.MethodGet, "/api/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status = %d, want 200", rec.Code)
	}
	st := decodeStatus(t, rec)
	if st.Platform != "linux" || st.AppVersion != app.AppVersion {
		t.Fatalf("unexpected platform/version: %+v", st)
	}
	if !st.Steam.Found || st.Steam.Root != "/fake/steam" || st.Steam.Build != "1799000000" {
		t.Fatalf("unexpected steam status: %+v", st.Steam)
	}
	if st.Engine.ID != "slssteam" || st.Engine.Installed || st.Engine.Compatible != nil {
		t.Fatalf("unexpected initial engine status: %+v", st.Engine)
	}
	if len(st.Problems) != 1 || st.Problems[0] != "SLSsteam no está instalado todavía." {
		t.Fatalf("unexpected initial problems: %#v", st.Problems)
	}

	// 2. GET /api/logs
	recLogs := doJSON(t, h, http.MethodGet, "/api/logs", "")
	if recLogs.Code != http.StatusOK {
		t.Fatalf("GET /api/logs = %d, want 200", recLogs.Code)
	}
	var logs app.LogsResponse
	if err := json.Unmarshal(recLogs.Body.Bytes(), &logs); err != nil {
		t.Fatal(err)
	}
	wantLogs := []string{"line 1", "SLSsteam initialized"}
	if !reflect.DeepEqual(logs.Lines, wantLogs) {
		t.Fatalf("logs.Lines = %#v, want %#v", logs.Lines, wantLogs)
	}

	// 3. POST /api/engine/install
	recInstall := doJSON(t, h, http.MethodPost, "/api/engine/install", "")
	if recInstall.Code != http.StatusOK {
		t.Fatalf("POST /api/engine/install = %d (%s)", recInstall.Code, recInstall.Body.String())
	}
	st = decodeStatus(t, recInstall)
	if !st.Engine.Installed || st.Engine.Version != "20261217170016" {
		t.Fatalf("engine not installed: %+v", st.Engine)
	}
	if st.Engine.Compatible == nil || !*st.Engine.Compatible {
		t.Fatalf("expected compatible=true, got %+v", st.Engine.Compatible)
	}

	// 4. POST /api/games/{appid}/enable
	recEnable := doJSON(t, h, http.MethodPost, "/api/games/1422450/enable", `{"enabled":true}`)
	if recEnable.Code != http.StatusOK {
		t.Fatalf("POST enable = %d (%s)", recEnable.Code, recEnable.Body.String())
	}
	st = decodeStatus(t, recEnable)
	if !reflect.DeepEqual(eng.appliedIDs, []int{1422450}) {
		t.Fatalf("appliedIDs = %#v, want [1422450]", eng.appliedIDs)
	}
	if len(st.Games) != 1 || !st.Games[0].Enabled || st.Games[0].AppID != 1422450 {
		t.Fatalf("unexpected games after enable: %+v", st.Games)
	}

	// 5. POST /api/games/add
	recAdd := doJSON(t, h, http.MethodPost, "/api/games/add", `{"appid":413150}`)
	if recAdd.Code != http.StatusOK {
		t.Fatalf("POST add = %d (%s)", recAdd.Code, recAdd.Body.String())
	}
	st = decodeStatus(t, recAdd)
	if !reflect.DeepEqual(eng.appliedIDs, []int{413150, 1422450}) {
		t.Fatalf("appliedIDs = %#v, want [413150 1422450]", eng.appliedIDs)
	}
	wantGames := []app.GameStatus{
		{AppID: 1422450, Name: "Deadlock", Installed: true, Enabled: true},
		{AppID: 413150, Name: "Stardew Valley", Installed: false, Enabled: true},
	}
	if !reflect.DeepEqual(st.Games, wantGames) {
		t.Fatalf("games = %#v, want %#v", st.Games, wantGames)
	}

	// 6. POST /api/engine/apply
	recApply := doJSON(t, h, http.MethodPost, "/api/engine/apply", "")
	if recApply.Code != http.StatusOK {
		t.Fatalf("POST apply = %d", recApply.Code)
	}

	// 7. POST /api/steam/restart
	recRestart := doJSON(t, h, http.MethodPost, "/api/steam/restart", "")
	if recRestart.Code != http.StatusOK {
		t.Fatalf("POST restart = %d (%s)", recRestart.Code, recRestart.Body.String())
	}
	st = decodeStatus(t, recRestart)
	if !eng.stopped || !eng.started || !st.Steam.Running || !st.Steam.EngineLoaded {
		t.Fatalf("restart did not start steam with engine: %+v", st.Steam)
	}

	// 8. POST /api/games/{appid}/play
	recPlay := doJSON(t, h, http.MethodPost, "/api/games/1422450/play", "")
	if recPlay.Code != http.StatusOK {
		t.Fatalf("POST play = %d (%s)", recPlay.Code, recPlay.Body.String())
	}
	if env.openedGame != 1422450 {
		t.Fatalf("openedGame = %d, want 1422450", env.openedGame)
	}

	// 9. POST /api/freeze
	recFreeze := doJSON(t, h, http.MethodPost, "/api/freeze", `{"enabled":true}`)
	if recFreeze.Code != http.StatusOK {
		t.Fatalf("POST freeze = %d", recFreeze.Code)
	}
	st = decodeStatus(t, recFreeze)
	if !st.Freeze.Enabled {
		t.Fatalf("expected freeze.enabled=true")
	}

	// 10. POST /api/downgrade
	recDown := doJSON(t, h, http.MethodPost, "/api/downgrade", "")
	if recDown.Code != http.StatusOK {
		t.Fatalf("POST downgrade = %d (%s)", recDown.Code, recDown.Body.String())
	}
	st = decodeStatus(t, recDown)
	if !eng.pinned || st.Steam.Build != "1797451042" {
		t.Fatalf("downgrade did not pin client: pinned=%v build=%q", eng.pinned, st.Steam.Build)
	}

	// 11. POST /api/engine/uninstall
	recUninst := doJSON(t, h, http.MethodPost, "/api/engine/uninstall", "")
	if recUninst.Code != http.StatusOK {
		t.Fatalf("POST uninstall = %d", recUninst.Code)
	}
	st = decodeStatus(t, recUninst)
	if st.Engine.Installed || st.Engine.Compatible != nil {
		t.Fatalf("expected uninstalled engine, got %+v", st.Engine)
	}
}

func TestAPIErrorsAndStatic(t *testing.T) {
	h, _, _ := newTestServer(t)

	// Method not allowed returns 405 JSON error.
	rec := doJSON(t, h, http.MethodPost, "/api/status", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/status = %d, want 405", rec.Code)
	}
	var errResp app.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp.Error == "" {
		t.Fatalf("expected JSON error body, got %q", rec.Body.String())
	}

	// Invalid appid returns 400 JSON error.
	recBadID := doJSON(t, h, http.MethodPost, "/api/games/abc/enable", `{"enabled":true}`)
	if recBadID.Code != http.StatusBadRequest {
		t.Fatalf("invalid appid = %d, want 400", recBadID.Code)
	}
	if err := json.Unmarshal(recBadID.Body.Bytes(), &errResp); err != nil || errResp.Error != "appid inválido" {
		t.Fatalf("unexpected error body: %q", recBadID.Body.String())
	}

	// Missing JSON body returns 400 JSON error.
	recNoBody := doJSON(t, h, http.MethodPost, "/api/freeze", "")
	if recNoBody.Code != http.StatusBadRequest {
		t.Fatalf("empty freeze body = %d, want 400", recNoBody.Code)
	}

	// Unknown /api/* route returns 404 JSON error.
	rec404 := doJSON(t, h, http.MethodGet, "/api/does-not-exist", "")
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unknown api route = %d, want 404", rec404.Code)
	}

	// Static root serves embedded UI.
	recRoot := doJSON(t, h, http.MethodGet, "/", "")
	if recRoot.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", recRoot.Code)
	}
	if !strings.Contains(recRoot.Body.String(), "<html") && !strings.Contains(recRoot.Body.String(), "<!doctype html>") && !strings.Contains(recRoot.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / did not return HTML content")
	}
}

func TestRequireLocalRequestRejectsForeignOrigins(t *testing.T) {
	h, _, _ := newTestServer(t)

	cases := []struct {
		name   string
		method string
		path   string
		header map[string]string
		want   int
	}{
		{"local get ok", http.MethodGet, "/api/status", map[string]string{"Host": "127.0.0.1:8123"}, http.StatusOK},
		{"foreign host", http.MethodGet, "/api/status", map[string]string{"Host": "evil.example:8123"}, http.StatusForbidden},
		{"foreign origin", http.MethodPost, "/api/freeze", map[string]string{"Host": "127.0.0.1:8123", "Origin": "http://evil.example", "Content-Type": "text/plain"}, http.StatusForbidden},
		{"text plain post", http.MethodPost, "/api/freeze", map[string]string{"Host": "127.0.0.1:8123", "Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"same origin post", http.MethodPost, "/api/freeze", map[string]string{"Host": "127.0.0.1:8123", "Origin": "http://127.0.0.1:8123", "Content-Type": "application/json"}, http.StatusOK},
	}
	for _, tc := range cases {
		body := ""
		if tc.method == http.MethodPost {
			body = `{"enabled":true}`
		}
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(body))
		for k, v := range tc.header {
			if k == "Host" {
				req.Host = v
				continue
			}
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestUnknownCompatibilityStaysUnknown(t *testing.T) {
	h, eng, _ := newTestServer(t)
	eng.installed = true
	eng.version = "20261217170016"
	eng.compatUnknown = true

	rec := doJSON(t, h, http.MethodGet, "/api/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	st := decodeStatus(t, rec)
	if st.Engine.Compatible != nil {
		t.Fatalf("Compatible = %v, want nil when the check could not run", *st.Engine.Compatible)
	}
}

func TestPlayWhenSteamNotLoadedStartsItWithGameURI(t *testing.T) {
	h, eng, env := newTestServer(t)
	eng.installed = true
	eng.version = "20261217170016"
	eng.compatOK = true
	env.running = true
	env.engineLoaded = false

	rec := doJSON(t, h, http.MethodPost, "/api/games/1422450/play", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST play = %d (%s)", rec.Code, rec.Body.String())
	}
	if len(eng.startArgs) != 1 || eng.startArgs[0] != "steam://rungameid/1422450" {
		t.Fatalf("start args = %v, want [steam://rungameid/1422450]", eng.startArgs)
	}
	if env.openedGame != 0 {
		t.Fatalf("openedGame = %d, want 0 (URI must be handed to the engine-launched Steam)", env.openedGame)
	}
}
