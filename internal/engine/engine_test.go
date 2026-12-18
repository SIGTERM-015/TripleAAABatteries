package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type memStore struct {
	version string
	files   map[string]string
}

func (m *memStore) EngineVersion() string             { return m.version }
func (m *memStore) SetEngineVersion(v string) error   { m.version = v; return nil }
func (m *memStore) InstalledFiles() map[string]string { return m.files }
func (m *memStore) SetInstalledFiles(f map[string]string) error {
	m.files = f
	return nil
}

func TestRenderSLSsteamConfig(t *testing.T) {
	template := `# Header comment
DisableFamilyShareLock: no
UseWhitelist: no
AdditionalApps:
FakeAppIds:
  999: 480
SafeMode: no
WarnHashMissmatch: yes
NotifyInit: no
API: yes
LogLevels: 0x10
`
	got := RenderSLSsteamConfig(template, []int{1422450, 730, 1422450})

	mustContain := []string{
		"DisableFamilyShareLock: yes",
		"SafeMode: yes",
		"API: no",
		"NotifyInit: yes",
		"WarnHashMissmatch: no",
		"LogLevels: 0xff",
		"FakeAppIds:\n  730: 480\n  1422450: 480\n",
	}
	for _, want := range mustContain {
		if !strings.Contains(got, want) {
			t.Errorf("RenderSLSsteamConfig output missing %q\n--- output ---\n%s", want, got)
		}
	}
	if strings.Contains(got, "999: 480") {
		t.Errorf("RenderSLSsteamConfig kept stale FakeAppIds entry 999:\n%s", got)
	}
	if strings.Contains(got, "AdditionalApps:\n  ") {
		t.Errorf("RenderSLSsteamConfig must not populate AdditionalApps:\n%s", got)
	}
}

func TestRenderSLSsteamConfigEmptyTemplate(t *testing.T) {
	got := RenderSLSsteamConfig("", []int{413150})
	if !strings.Contains(got, "DisableFamilyShareLock: yes") {
		t.Fatalf("missing DisableFamilyShareLock: yes:\n%s", got)
	}
	if !strings.Contains(got, "FakeAppIds:\n  413150: 480\n") {
		t.Fatalf("missing FakeAppIds entry:\n%s", got)
	}
}

func TestRenderOSTConfigAndStrip(t *testing.T) {
	existing := `
[custom]
keep_me = "yes"

[log]
level = "debug"
level = "trace"
file = "custom.log"

[family_share]
enabled = false
appids = [1]
`
	got := RenderOSTConfig(existing, []int{1422450, 730, 730})
	want := `[custom]
keep_me = "yes"

[log]
level = "info"
file = "custom.log"

[family_share]
enabled = true
appids = [730, 1422450]

[presence]
display = "spacewar"
`
	if got != want {
		t.Fatalf("RenderOSTConfig mismatch.\ngot:\n%s\nwant:\n%s", got, want)
	}

	stripped := StripOSTManagedKeys(got)
	wantStripped := `[custom]
keep_me = "yes"

[log]
file = "custom.log"
`
	if stripped != wantStripped {
		t.Fatalf("StripOSTManagedKeys mismatch.\ngot:\n%s\nwant:\n%s", stripped, wantStripped)
	}

	// Stripping a file with only our managed keys yields empty string.
	fresh := RenderOSTConfig("", []int{10, 20})
	if s := StripOSTManagedKeys(fresh); s != "" {
		t.Fatalf("expected empty string after stripping fresh OST config, got:\n%s", s)
	}
}

func TestFreezeRoundTrip(t *testing.T) {
	t.Run("no pre-existing steam.cfg", func(t *testing.T) {
		steamRoot := t.TempDir()
		appDir := t.TempDir()

		if IsFrozen(steamRoot) {
			t.Fatalf("expected IsFrozen=false initially")
		}
		if err := SetFreeze(steamRoot, appDir, true); err != nil {
			t.Fatalf("SetFreeze(true) error: %v", err)
		}
		if !IsFrozen(steamRoot) {
			t.Fatalf("expected IsFrozen=true after enable")
		}
		content, err := os.ReadFile(filepath.Join(steamRoot, "steam.cfg"))
		if err != nil {
			t.Fatalf("read steam.cfg: %v", err)
		}
		want := "BootStrapperInhibitAll=enable\nBootStrapperForceSelfUpdate=disable\n"
		if string(content) != want {
			t.Fatalf("steam.cfg = %q, want %q", string(content), want)
		}

		if err := SetFreeze(steamRoot, appDir, false); err != nil {
			t.Fatalf("SetFreeze(false) error: %v", err)
		}
		if IsFrozen(steamRoot) {
			t.Fatalf("expected IsFrozen=false after disable")
		}
		if _, err := os.Stat(filepath.Join(steamRoot, "steam.cfg")); !os.IsNotExist(err) {
			t.Fatalf("expected steam.cfg to be removed on restore, stat err=%v", err)
		}
	})

	t.Run("preserves existing steam.cfg and restores exact backup", func(t *testing.T) {
		steamRoot := t.TempDir()
		appDir := t.TempDir()
		orig := "CustomOption=1\nBootStrapperInhibitAll=disable\n"
		cfgPath := filepath.Join(steamRoot, "steam.cfg")
		if err := os.WriteFile(cfgPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}

		// Enabling twice must keep the original backup intact.
		if err := SetFreeze(steamRoot, appDir, true); err != nil {
			t.Fatalf("first SetFreeze(true) error: %v", err)
		}
		if err := SetFreeze(steamRoot, appDir, true); err != nil {
			t.Fatalf("second SetFreeze(true) error: %v", err)
		}
		if !IsFrozen(steamRoot) {
			t.Fatalf("expected IsFrozen=true")
		}
		enabledContent, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		wantEnabled := "CustomOption=1\nBootStrapperInhibitAll=enable\nBootStrapperForceSelfUpdate=disable\n"
		if string(enabledContent) != wantEnabled {
			t.Fatalf("steam.cfg while frozen = %q, want %q", string(enabledContent), wantEnabled)
		}

		if err := SetFreeze(steamRoot, appDir, false); err != nil {
			t.Fatalf("SetFreeze(false) error: %v", err)
		}
		restored, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(restored) != orig {
			t.Fatalf("restored steam.cfg = %q, want %q", string(restored), orig)
		}
	})
}

func TestParseUpdatesYAML(t *testing.T) {
	sample := `SafeModeHashes:
  20260624075231: #tag 20260528151547
    - ada282ad710c9d80a1f23fc50278731e7f98db16570d5393e3ee8708f1bf9fe4 #ubuntu12_32
  20261217170016: #tag 20261217170016
    - 4df65bc625b14bdc14254bd9a7930d21a6df4e2c8fbd4e9b5f5a38e440cf1b54 #steamrt64
    - f8d966ab4b05b4ad9871d20214d7decdef8d2d9753853686004ecb25b0335204 #arm
    - not-a-valid-hash
`
	got := ParseUpdatesYAML([]byte(sample))
	wantLatest := []string{
		"4df65bc625b14bdc14254bd9a7930d21a6df4e2c8fbd4e9b5f5a38e440cf1b54",
		"f8d966ab4b05b4ad9871d20214d7decdef8d2d9753853686004ecb25b0335204",
	}
	if !reflect.DeepEqual(got["20261217170016"], wantLatest) {
		t.Fatalf("got[20261217170016] = %#v, want %#v", got["20261217170016"], wantLatest)
	}
	// Verify #tag alias indexing as well.
	wantAlias := []string{"ada282ad710c9d80a1f23fc50278731e7f98db16570d5393e3ee8708f1bf9fe4"}
	if !reflect.DeepEqual(got["20260528151547"], wantAlias) {
		t.Fatalf("got[tag 20260528151547] = %#v, want %#v", got["20260528151547"], wantAlias)
	}
}

func TestSelectOSTTargetBuilds(t *testing.T) {
	raw := `{
  "1788652215": {
    "channel": "stable",
    "steamclient64.dll": "aaaa",
    "SteamUI.dll": "bbbb"
  },
  "1799999999": {
    "channel": "beta",
    "steamclient64.dll": "cccc",
    "SteamUI.dll": "dddd"
  },
  "1795000000": {
    "channel": "stable",
    "steamclient64.dll": "eeee",
    "steamui.dll": "ffff"
  },
  "1796000000": {
    "channel": "stable",
    "steamclient64.dll": "1111",
    "SteamUI.dll": ""
  }
}`
	got, err := SelectOSTTargetBuilds([]byte(raw))
	if err != nil {
		t.Fatalf("SelectOSTTargetBuilds error: %v", err)
	}
	want := []OSTBuildEntry{
		{
			Build:           "1795000000",
			BuildNum:        1795000000,
			Channel:         "stable",
			SteamClientHash: "eeee",
			SteamUIHash:     "ffff",
		},
		{
			Build:           "1788652215",
			BuildNum:        1788652215,
			Channel:         "stable",
			SteamClientHash: "aaaa",
			SteamUIHash:     "bbbb",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SelectOSTTargetBuilds = %#v, want %#v", got, want)
	}
}

func TestFindWin64ManifestAndProxy(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/commits":
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`[{"sha":"sha_target"}]`))
				return
			}
			w.Header().Set("Link", `<`+srv.URL+`/commits?page=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"sha":"sha_newer"}]`))
		case "/raw/sha_newer/ClientManifest/steam_client_win64":
			_, _ = w.Write([]byte(`"win64" { "version" "1799000000" }`))
		case "/raw/sha_target/ClientManifest/steam_client_win64":
			_, _ = w.Write([]byte(`"win64" { "version" "1788652215" }`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	manifest, err := FindWin64Manifest(context.Background(), srv.Client(), srv.URL+"/commits", srv.URL+"/raw", "1788652215")
	if err != nil {
		t.Fatalf("FindWin64Manifest error: %v", err)
	}
	if !strings.Contains(string(manifest), "1788652215") {
		t.Fatalf("unexpected manifest content: %s", string(manifest))
	}

	// Test localhost proxy handler behavior.
	proxy := NewManifestProxyHandler(manifest)

	rec1 := httptest.NewRecorder()
	proxy.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/steam_client_win64", nil))
	if rec1.Code != http.StatusOK || rec1.Body.String() != string(manifest) {
		t.Fatalf("manifest endpoint returned %d / %q", rec1.Code, rec1.Body.String())
	}

	rec2 := httptest.NewRecorder()
	proxy.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/tenfoot_images_all.zip", nil))
	if rec2.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", rec2.Code)
	}
	if loc := rec2.Header().Get("Location"); loc != "https://client-update.steamstatic.com/tenfoot_images_all.zip" {
		t.Fatalf("redirect Location = %q", loc)
	}
}

func TestSLSsteamCompatible(t *testing.T) {
	tmp := t.TempDir()
	steamRoot := filepath.Join(tmp, "steam")
	if err := os.MkdirAll(filepath.Join(steamRoot, "steamrt64"), 0o755); err != nil {
		t.Fatal(err)
	}
	clientBytes := []byte("fake-steamclient-so")
	if err := os.WriteFile(filepath.Join(steamRoot, "steamrt64", "steamclient.so"), clientBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	clientHash := sha256Bytes(clientBytes)

	soPath := filepath.Join(tmp, "SLSsteam.so")
	if err := os.WriteFile(soPath, []byte("fake-so"), 0o755); err != nil {
		t.Fatal(err)
	}

	var yamlResp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(yamlResp))
	}))
	defer srv.Close()

	store := &memStore{version: "20261217170016"}
	eng := &SLSsteam{
		steamRoot:      steamRoot,
		soPath:         soPath,
		store:          store,
		updatesYAMLURL: srv.URL,
		httpClient:     srv.Client(),
	}

	yamlResp = "SafeModeHashes:\n  20261217170016:\n    - " + clientHash + " #steamrt64\n"
	got, detail := eng.Compatible(context.Background())
	if got == nil || !*got || detail != "compatible con tu versión de Steam" {
		t.Fatalf("Compatible(match) = (%v, %q), want (true, compatible...)", got, detail)
	}

	yamlResp = "SafeModeHashes:\n  20261217170016:\n    - 0000000000000000000000000000000000000000000000000000000000000000\n"
	got, _ = eng.Compatible(context.Background())
	if got == nil || *got {
		t.Fatalf("Compatible(mismatch) = %v, want false", got)
	}

	srv.Close()
	got, detail = eng.Compatible(context.Background())
	if got != nil || detail != "no se pudo comprobar" {
		t.Fatalf("Compatible(network error) = (%v, %q), want (nil, %q)", got, detail, "no se pudo comprobar")
	}
}

func TestRenderOSTConfigKeepsMultilineArraysIntact(t *testing.T) {
	existing := `[family_share]
enabled = false
appids = [
  1,
  2,
]

[log]
level = "debug"
`
	got := RenderOSTConfig(existing, []int{10, 20})
	want := `[family_share]
enabled = true
appids = [10, 20]

[log]
level = "info"

[presence]
display = "spacewar"
`
	if got != want {
		t.Fatalf("RenderOSTConfig mismatch:\n got: %q\nwant: %q", got, want)
	}
}
