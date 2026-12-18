package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/engine"
	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

// Environment abstracts OS and Steam interactions so App can be unit-tested cleanly.
type Environment interface {
	DiscoverSteamRoot() string
	BuildVersion(root string) string
	InstalledGames(root string) []steam.InstalledGame
	IsSteamRunning() bool
	IsEngineLoaded(marker string) bool
	OpenGame(appID int) error
	IsFrozen(root string) bool
	SetFreeze(root, appDir string, enabled bool) error
	ResolveAppName(ctx context.Context, appID int) string
}

type realEnvironment struct {
	httpClient *http.Client
}

func newRealEnvironment() *realEnvironment {
	return &realEnvironment{
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func (r *realEnvironment) DiscoverSteamRoot() string { return steam.DiscoverRoot() }
func (r *realEnvironment) BuildVersion(root string) string {
	return steam.BuildVersion(root)
}
func (r *realEnvironment) InstalledGames(root string) []steam.InstalledGame {
	return steam.InstalledGames(root)
}
func (r *realEnvironment) IsSteamRunning() bool              { return steam.IsRunning() }
func (r *realEnvironment) IsEngineLoaded(marker string) bool { return steam.IsEngineLoaded(marker) }
func (r *realEnvironment) OpenGame(appID int) error          { return steam.OpenGame(appID) }
func (r *realEnvironment) IsFrozen(root string) bool         { return engine.IsFrozen(root) }
func (r *realEnvironment) SetFreeze(root, appDir string, enabled bool) error {
	return engine.SetFreeze(root, appDir, enabled)
}

func (r *realEnvironment) ResolveAppName(ctx context.Context, appID int) string {
	url := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%d&filters=basic", appID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "TripleAAABatteries/"+AppVersion)
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ""
	}
	var parsed map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	entry, ok := parsed[strconv.Itoa(appID)]
	if !ok || !entry.Success {
		return ""
	}
	return strings.TrimSpace(entry.Data.Name)
}

type configStore struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func newConfigStore(path string) (*configStore, error) {
	s := &configStore{
		path: path,
		cfg: Config{
			EnabledAppIDs:  []int{},
			InstalledFiles: map[string]string{},
		},
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("no se pudo leer config.json: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, &s.cfg); err != nil {
		return nil, fmt.Errorf("config.json contiene JSON inválido: %w", err)
	}
	if s.cfg.EnabledAppIDs == nil {
		s.cfg.EnabledAppIDs = []int{}
	}
	if s.cfg.InstalledFiles == nil {
		s.cfg.InstalledFiles = map[string]string{}
	}
	return s, nil
}

func (s *configStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear el directorio de configuración: %w", err)
	}
	encoded, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (s *configStore) EnabledAppIDs() []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make([]int, len(s.cfg.EnabledAppIDs))
	copy(cp, s.cfg.EnabledAppIDs)
	return cp
}

func (s *configStore) SetGameEnabled(appID int, enabled bool) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := make(map[int]struct{}, len(s.cfg.EnabledAppIDs)+1)
	for _, id := range s.cfg.EnabledAppIDs {
		if id > 0 {
			set[id] = struct{}{}
		}
	}
	if enabled {
		set[appID] = struct{}{}
	} else {
		delete(set, appID)
	}
	out := make([]int, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Ints(out)
	s.cfg.EnabledAppIDs = out
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := make([]int, len(out))
	copy(cp, out)
	return cp, nil
}

func (s *configStore) EngineVersion() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.EngineVersion
}

func (s *configStore) SetEngineVersion(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.EngineVersion = version
	return s.saveLocked()
}

func (s *configStore) InstalledFiles() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]string, len(s.cfg.InstalledFiles))
	for k, v := range s.cfg.InstalledFiles {
		cp[k] = v
	}
	return cp
}

func (s *configStore) SetInstalledFiles(files map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make(map[string]string, len(files))
	for k, v := range files {
		cp[k] = v
	}
	s.cfg.InstalledFiles = cp
	return s.saveLocked()
}

// App coordinates config persistence, Steam inspection, and engine lifecycle operations.
type App struct {
	platform string
	appDir   string
	store    *configStore
	engine   engine.Engine
	env      Environment

	opMu sync.Mutex

	namesMu     sync.RWMutex
	customNames map[int]string

	cacheMu         sync.Mutex
	cacheTTL        time.Duration
	latestVer       string
	latestCheckedAt time.Time
	compatKey       string
	compatOK        bool
	compatDetail    string
	compatCheckedAt time.Time
}

// New initializes App using the user's standard config directory and platform default engine.
func New() (*App, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("no se pudo determinar el directorio de configuración: %w", err)
	}
	appDir := filepath.Join(cfgDir, "TripleAAABatteries")
	store, err := newConfigStore(filepath.Join(appDir, "config.json"))
	if err != nil {
		return nil, err
	}
	env := newRealEnvironment()
	steamRoot := env.DiscoverSteamRoot()
	eng := engine.NewDefault(steamRoot, appDir, store)

	return &App{
		platform:    runtime.GOOS,
		appDir:      appDir,
		store:       store,
		engine:      eng,
		env:         env,
		customNames: make(map[int]string),
		cacheTTL:    2 * time.Minute,
	}, nil
}

// NewWithDeps builds an App with explicit dependencies (intended for unit/HTTP tests).
func NewWithDeps(platform, appDir string, eng engine.Engine, env Environment) (*App, error) {
	store, err := newConfigStore(filepath.Join(appDir, "config.json"))
	if err != nil {
		return nil, err
	}
	return &App{
		platform:    platform,
		appDir:      appDir,
		store:       store,
		engine:      eng,
		env:         env,
		customNames: make(map[int]string),
		cacheTTL:    0,
	}, nil
}

func (a *App) invalidateCache() {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	a.latestCheckedAt = time.Time{}
	a.compatCheckedAt = time.Time{}
}

func (a *App) getLatestVersion(ctx context.Context) string {
	a.cacheMu.Lock()
	if a.cacheTTL > 0 && time.Since(a.latestCheckedAt) < a.cacheTTL && a.latestVer != "" {
		v := a.latestVer
		a.cacheMu.Unlock()
		return v
	}
	a.cacheMu.Unlock()

	v, err := a.engine.LatestVersion(ctx)
	if err != nil {
		return ""
	}

	a.cacheMu.Lock()
	a.latestVer = v
	a.latestCheckedAt = time.Now()
	a.cacheMu.Unlock()
	return v
}

func (a *App) getCompatibility(ctx context.Context, engineVer, steamBuild string) (bool, string) {
	key := engineVer + "|" + steamBuild
	a.cacheMu.Lock()
	if a.cacheTTL > 0 && a.compatKey == key && time.Since(a.compatCheckedAt) < a.cacheTTL {
		ok, detail := a.compatOK, a.compatDetail
		a.cacheMu.Unlock()
		return ok, detail
	}
	a.cacheMu.Unlock()

	ok, detail := a.engine.Compatible(ctx)

	a.cacheMu.Lock()
	// Do not cache transient network failures for long.
	if detail != "no se pudo comprobar" {
		a.compatKey = key
		a.compatOK = ok
		a.compatDetail = detail
		a.compatCheckedAt = time.Now()
	}
	a.cacheMu.Unlock()
	return ok, detail
}

func (a *App) engineProcessMarker() string {
	switch a.engine.ID() {
	case "slssteam":
		return "SLSsteam"
	case "ost":
		return "OpenSteamTool"
	default:
		return a.engine.Name()
	}
}

// Status assembles the current full Status snapshot for GET /api/status.
func (a *App) Status(ctx context.Context) Status {
	steamRoot := a.env.DiscoverSteamRoot()
	steamFound := steamRoot != ""
	steamBuild := ""
	frozen := false
	if steamFound {
		steamBuild = a.env.BuildVersion(steamRoot)
		frozen = a.env.IsFrozen(steamRoot)
	}
	running := a.env.IsSteamRunning()
	engineLoaded := false
	if running {
		engineLoaded = a.env.IsEngineLoaded(a.engineProcessMarker())
	}

	installed := a.engine.Installed()
	instVer := a.engine.InstalledVersion()
	latestVer := a.getLatestVersion(ctx)
	updateAvail := installed && latestVer != "" && instVer != "" && latestVer != instVer

	var compatPtr *bool
	detail := ""
	if installed {
		ok, msg := a.getCompatibility(ctx, instVer, steamBuild)
		compatPtr = &ok
		detail = msg
	} else {
		_, msg := a.engine.Compatible(ctx)
		if msg != "" {
			detail = msg
		} else {
			detail = fmt.Sprintf("%s no está instalado", a.engine.Name())
		}
	}

	games := a.buildGamesList(steamRoot)
	problems := a.buildProblems(steamFound, running, engineLoaded, installed, compatPtr, detail)

	return Status{
		Platform:   a.platform,
		AppVersion: AppVersion,
		Steam: SteamStatus{
			Found:        steamFound,
			Root:         steamRoot,
			Build:        steamBuild,
			Running:      running,
			EngineLoaded: engineLoaded,
		},
		Engine: EngineStatus{
			ID:              a.engine.ID(),
			Name:            a.engine.Name(),
			License:         a.engine.License(),
			Installed:       installed,
			Version:         instVer,
			LatestVersion:   latestVer,
			UpdateAvailable: updateAvail,
			Compatible:      compatPtr,
			Detail:          detail,
		},
		Freeze:   FreezeStatus{Enabled: frozen},
		Games:    games,
		Problems: problems,
	}
}

func (a *App) buildGamesList(steamRoot string) []GameStatus {
	enabledIDs := a.store.EnabledAppIDs()
	enabledSet := make(map[int]bool, len(enabledIDs))
	for _, id := range enabledIDs {
		enabledSet[id] = true
	}

	byID := make(map[int]GameStatus)
	if steamRoot != "" {
		for _, g := range a.env.InstalledGames(steamRoot) {
			name := g.Name
			if name == "" {
				name = fmt.Sprintf("App %d", g.AppID)
			}
			byID[g.AppID] = GameStatus{
				AppID:     g.AppID,
				Name:      name,
				Installed: true,
				Enabled:   enabledSet[g.AppID],
			}
		}
	}

	a.namesMu.RLock()
	for _, id := range enabledIDs {
		if _, exists := byID[id]; exists {
			continue
		}
		name := a.customNames[id]
		if name == "" {
			name = fmt.Sprintf("App %d", id)
		}
		byID[id] = GameStatus{
			AppID:     id,
			Name:      name,
			Installed: false,
			Enabled:   true,
		}
	}
	a.namesMu.RUnlock()

	games := make([]GameStatus, 0, len(byID))
	for _, g := range byID {
		games = append(games, g)
	}
	sort.Slice(games, func(i, j int) bool {
		ni := strings.ToLower(games[i].Name)
		nj := strings.ToLower(games[j].Name)
		if ni != nj {
			return ni < nj
		}
		return games[i].AppID < games[j].AppID
	})
	return games
}

func (a *App) buildProblems(steamFound, running, engineLoaded, installed bool, compat *bool, detail string) []string {
	problems := []string{}
	if !steamFound {
		problems = append(problems, "No se encontró Steam instalado en este equipo.")
	}
	if !installed {
		problems = append(problems, fmt.Sprintf("%s no está instalado todavía.", a.engine.Name()))
	} else {
		if compat != nil && !*compat {
			if detail == "no se pudo comprobar" {
				problems = append(problems, "No se pudo comprobar si tu versión de Steam es compatible con el motor.")
			} else {
				problems = append(problems, fmt.Sprintf("Tu versión de Steam no está soportada por %s (%s).", a.engine.Name(), detail))
			}
		}
		if engine.HasLogAbortMarker(a.engine.LogTail(80)) {
			problems = append(problems, "El motor se detuvo al iniciar Steam en el último arranque. Revisa los registros.")
		}
		if steamFound && running && !engineLoaded {
			problems = append(problems, "Steam está abierto sin TripleAAABatteries cargado. Reinicia Steam desde aquí para activarlo.")
		}
	}
	return problems
}

// Logs returns the last n lines from the engine log (default 80).
func (a *App) Logs(n int) []string {
	if n <= 0 {
		n = 80
	}
	lines := a.engine.LogTail(n)
	if lines == nil {
		return []string{}
	}
	return lines
}

// SetGameEnabled toggles a game in config.json and applies the updated engine config when installed.
func (a *App) SetGameEnabled(ctx context.Context, appID int, enabled bool) (Status, error) {
	if appID <= 0 {
		return Status{}, errors.New("el AppID debe ser un número entero positivo")
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()

	ids, err := a.store.SetGameEnabled(appID, enabled)
	if err != nil {
		return Status{}, err
	}
	if a.engine.Installed() {
		if err := a.engine.Apply(ctx, ids); err != nil {
			return Status{}, err
		}
	}
	return a.Status(ctx), nil
}

// AddGame manually adds an AppID (not necessarily installed), resolves its name best-effort,
// enables it in config, and applies the engine config if installed.
func (a *App) AddGame(ctx context.Context, appID int) (Status, error) {
	if appID <= 0 {
		return Status{}, errors.New("el AppID debe ser un número entero positivo")
	}
	if name := a.env.ResolveAppName(ctx, appID); name != "" {
		a.namesMu.Lock()
		a.customNames[appID] = name
		a.namesMu.Unlock()
	}
	return a.SetGameEnabled(ctx, appID, true)
}

// InstallEngine downloads/extracts the active engine and writes its initial config.
func (a *App) InstallEngine(ctx context.Context) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if err := a.engine.Install(ctx); err != nil {
		return Status{}, err
	}
	if err := a.engine.Apply(ctx, a.store.EnabledAppIDs()); err != nil {
		return Status{}, err
	}
	a.invalidateCache()
	return a.Status(ctx), nil
}

// UninstallEngine removes installed engine files (hash-checked) and resets state.
func (a *App) UninstallEngine(ctx context.Context) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if err := a.engine.Uninstall(ctx); err != nil {
		return Status{}, err
	}
	a.invalidateCache()
	return a.Status(ctx), nil
}

// ApplyEngine rewrites the engine config for the current enabled games.
func (a *App) ApplyEngine(ctx context.Context) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if !a.engine.Installed() {
		return Status{}, fmt.Errorf("%s no está instalado", a.engine.Name())
	}
	if err := a.engine.Apply(ctx, a.store.EnabledAppIDs()); err != nil {
		return Status{}, err
	}
	return a.Status(ctx), nil
}

// RestartSteam stops Steam if running, refreshes engine config, and launches Steam with the engine.
func (a *App) RestartSteam(ctx context.Context) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if a.env.DiscoverSteamRoot() == "" {
		return Status{}, errors.New("no se encontró Steam instalado en este equipo")
	}
	if !a.engine.Installed() {
		return Status{}, fmt.Errorf("instala %s antes de reiniciar Steam con TripleAAABatteries", a.engine.Name())
	}
	if err := a.engine.StopSteam(ctx); err != nil {
		return Status{}, err
	}
	if err := a.engine.Apply(ctx, a.store.EnabledAppIDs()); err != nil {
		return Status{}, err
	}
	if err := a.engine.StartSteam(ctx); err != nil {
		return Status{}, err
	}
	return a.Status(ctx), nil
}

// PlayGame ensures Steam is running with the engine loaded, then opens steam://rungameid/<appid>.
func (a *App) PlayGame(ctx context.Context, appID int) (Status, error) {
	if appID <= 0 {
		return Status{}, errors.New("el AppID debe ser un número entero positivo")
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if a.env.DiscoverSteamRoot() == "" {
		return Status{}, errors.New("no se encontró Steam instalado en este equipo")
	}
	if !a.engine.Installed() {
		return Status{}, fmt.Errorf("instala %s antes de abrir juegos con TripleAAABatteries", a.engine.Name())
	}

	running := a.env.IsSteamRunning()
	loaded := running && a.env.IsEngineLoaded(a.engineProcessMarker())
	if !running || !loaded {
		if running {
			if err := a.engine.StopSteam(ctx); err != nil {
				return Status{}, err
			}
		}
		if err := a.engine.Apply(ctx, a.store.EnabledAppIDs()); err != nil {
			return Status{}, err
		}
		if err := a.engine.StartSteam(ctx); err != nil {
			return Status{}, err
		}
		// Give Steam a moment to come up before handing it the rungameid URI.
		deadline := time.NewTimer(3 * time.Second)
		ticker := time.NewTicker(200 * time.Millisecond)
		for !a.env.IsSteamRunning() {
			select {
			case <-ctx.Done():
				deadline.Stop()
				ticker.Stop()
				return Status{}, ctx.Err()
			case <-deadline.C:
				goto openNow
			case <-ticker.C:
			}
		}
	openNow:
		deadline.Stop()
		ticker.Stop()
	}

	if err := a.env.OpenGame(appID); err != nil {
		return Status{}, err
	}
	return a.Status(ctx), nil
}

// SetFreeze enables or disables the steam.cfg update freeze.
func (a *App) SetFreeze(ctx context.Context, enabled bool) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	steamRoot := a.env.DiscoverSteamRoot()
	if steamRoot == "" {
		return Status{}, errors.New("no se encontró Steam instalado en este equipo")
	}
	if err := a.env.SetFreeze(steamRoot, a.appDir, enabled); err != nil {
		return Status{}, err
	}
	return a.Status(ctx), nil
}

// Downgrade pins Steam to the latest client build supported by the active engine.
func (a *App) Downgrade(ctx context.Context) (Status, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	if a.env.DiscoverSteamRoot() == "" {
		return Status{}, errors.New("no se encontró Steam instalado en este equipo")
	}
	if !a.engine.Installed() {
		return Status{}, fmt.Errorf("instala %s antes de cambiar la versión de Steam", a.engine.Name())
	}
	if err := a.engine.PinSupportedClient(ctx); err != nil {
		return Status{}, err
	}
	a.invalidateCache()
	return a.Status(ctx), nil
}
