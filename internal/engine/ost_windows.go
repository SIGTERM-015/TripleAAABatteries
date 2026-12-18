//go:build windows

package engine

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

// OST implements the Windows Engine backed by OpenSteamTool 1.5.8.
type OST struct {
	steamRoot      string
	appDir         string
	store          Store
	downloadURL    string
	versionsURL    string
	patternBaseURL string
	commitsURL     string
	rawBaseURL     string
	httpClient     *http.Client
	downloadClient *http.Client
}

// NewOST creates a Windows OpenSteamTool engine instance.
func NewOST(steamRoot, appDir string, store Store) *OST {
	return &OST{
		steamRoot:      steamRoot,
		appDir:         appDir,
		store:          store,
		downloadURL:    ostDownloadURL,
		versionsURL:    ostVersionsURL,
		patternBaseURL: ostPatternBaseURL,
		commitsURL:     steamTrackingCommitsURL,
		rawBaseURL:     steamTrackingRawBaseURL,
		httpClient:     newHTTPClient(),
		downloadClient: newDownloadClient(),
	}
}

func (o *OST) ID() string      { return "ost" }
func (o *OST) Name() string    { return "OpenSteamTool" }
func (o *OST) License() string { return "GPL-3.0" }

func (o *OST) Installed() bool {
	if o.steamRoot == "" {
		return false
	}
	for _, dll := range ostDLLNames {
		if !fileExists(filepath.Join(o.steamRoot, dll)) {
			return false
		}
	}
	return true
}

func (o *OST) InstalledVersion() string {
	if !o.Installed() {
		return ""
	}
	if o.store != nil && o.store.EngineVersion() != "" {
		return o.store.EngineVersion()
	}
	return ostVersion
}

func (o *OST) LatestVersion(_ context.Context) (string, error) {
	return ostVersion, nil
}

func (o *OST) Install(ctx context.Context) error {
	if o.steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	if steam.IsRunning() {
		if err := o.StopSteam(ctx); err != nil {
			return err
		}
	}

	tmpZip, err := downloadToTemp(ctx, o.downloadClient, o.downloadURL, "opensteamtool-*.zip")
	if err != nil {
		return fmt.Errorf("no se pudo descargar OpenSteamTool: %w", err)
	}
	defer os.Remove(tmpZip)

	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		return fmt.Errorf("no se pudo abrir el zip de OpenSteamTool: %w", err)
	}
	defer zr.Close()

	wanted := make(map[string]bool, len(ostDLLNames))
	for _, n := range ostDLLNames {
		wanted[strings.ToLower(n)] = true
	}

	extracted := make(map[string][]byte, len(ostDLLNames))
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !wanted[strings.ToLower(base)] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("error extrayendo %s: %w", base, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("error leyendo %s: %w", base, err)
		}
		extracted[strings.ToLower(base)] = data
	}

	hashes := make(map[string]string, len(ostDLLNames))
	for _, dll := range ostDLLNames {
		data, ok := extracted[strings.ToLower(dll)]
		if !ok || len(data) == 0 {
			return fmt.Errorf("el zip de OpenSteamTool no contiene %s", dll)
		}
		dest := filepath.Join(o.steamRoot, dll)
		if err := writeFileAtomic(dest, data, 0o644); err != nil {
			return fmt.Errorf("no se pudo copiar %s a Steam: %w", dll, err)
		}
		hashes[dll] = sha256Bytes(data)
	}

	if o.store != nil {
		if err := o.store.SetInstalledFiles(hashes); err != nil {
			return err
		}
		if err := o.store.SetEngineVersion(ostVersion); err != nil {
			return err
		}
	}
	return nil
}

func (o *OST) Uninstall(ctx context.Context) error {
	if o.steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	if steam.IsRunning() {
		if err := o.StopSteam(ctx); err != nil {
			return err
		}
	}

	var recorded map[string]string
	if o.store != nil {
		recorded = o.store.InstalledFiles()
	}

	for _, dll := range ostDLLNames {
		dest := filepath.Join(o.steamRoot, dll)
		if !fileExists(dest) {
			continue
		}
		if expected := recorded[dll]; expected != "" {
			actual, err := sha256File(dest)
			if err != nil {
				return fmt.Errorf("no se pudo verificar %s antes de eliminar: %w", dll, err)
			}
			if !strings.EqualFold(actual, expected) {
				return fmt.Errorf("%s fue modificado externamente; no se eliminó por seguridad", dll)
			}
		}
		if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no se pudo eliminar %s: %w", dll, err)
		}
	}

	if err := restoreManifestBackup(o.steamRoot, o.appDir); err != nil {
		return err
	}
	if err := SetFreeze(o.steamRoot, o.appDir, false); err != nil {
		return fmt.Errorf("no se pudo desactivar el bloqueo de actualizaciones: %w", err)
	}

	cfgPath := filepath.Join(o.steamRoot, "opensteamtool.toml")
	if data, err := os.ReadFile(cfgPath); err == nil {
		remaining := StripOSTManagedKeys(string(data))
		if remaining == "" {
			_ = os.Remove(cfgPath)
		} else {
			if err := writeFileAtomic(cfgPath, []byte(remaining), 0o644); err != nil {
				return fmt.Errorf("no se pudo limpiar opensteamtool.toml: %w", err)
			}
		}
	}

	if o.store != nil {
		if err := o.store.SetInstalledFiles(map[string]string{}); err != nil {
			return err
		}
		if err := o.store.SetEngineVersion(""); err != nil {
			return err
		}
	}
	return nil
}

func (o *OST) Apply(_ context.Context, enabledAppIDs []int) error {
	if o.steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	cfgPath := filepath.Join(o.steamRoot, "opensteamtool.toml")
	existing := ""
	if data, err := os.ReadFile(cfgPath); err == nil {
		existing = string(data)
	}
	rendered := RenderOSTConfig(existing, enabledAppIDs)
	if err := writeFileAtomic(cfgPath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("no se pudo escribir opensteamtool.toml: %w", err)
	}
	return nil
}

func (o *OST) Compatible(ctx context.Context) (*bool, string) {
	yes, no := true, false
	if !o.Installed() {
		return &no, "OpenSteamTool no está instalado"
	}
	clientHash, err := sha256File(filepath.Join(o.steamRoot, "steamclient64.dll"))
	if err != nil {
		return nil, "no se encontró steamclient64.dll"
	}
	uiHash, err := sha256File(filepath.Join(o.steamRoot, "steamui.dll"))
	if err != nil {
		return nil, "no se encontró steamui.dll"
	}

	clientOK, clientNetErr := o.patternExists(ctx, "steamclient", clientHash)
	if clientNetErr {
		return nil, "no se pudo comprobar"
	}
	uiOK, uiNetErr := o.patternExists(ctx, "steamui", uiHash)
	if uiNetErr {
		return nil, "no se pudo comprobar"
	}
	if clientOK && uiOK {
		return &yes, "compatible con tu versión de Steam"
	}
	return &no, "tu versión de Steam aún no está soportada por OpenSteamTool"
}

func (o *OST) patternExists(ctx context.Context, component, sha string) (ok bool, netErr bool) {
	url := fmt.Sprintf("%s/%s/%s.toml", strings.TrimRight(o.patternBaseURL, "/"), component, strings.ToLower(sha))
	_, status, _, err := httpGetBytes(ctx, o.httpClient, url)
	if err != nil {
		return false, true
	}
	if status == http.StatusOK {
		return true, false
	}
	if status >= 500 {
		return false, true
	}
	return false, false
}

func (o *OST) StartSteam(_ context.Context, args ...string) error {
	return steam.Start(o.steamRoot, nil, args...)
}

func (o *OST) StopSteam(ctx context.Context) error {
	return steam.Stop(ctx, o.steamRoot)
}

func (o *OST) LogTail(n int) []string {
	if o.steamRoot == "" {
		return []string{}
	}
	netLog := filepath.Join(o.steamRoot, "opensteamtool", "netpacket.log")
	if fileExists(netLog) {
		return readLastLines(netLog, n)
	}
	mainLog := filepath.Join(o.steamRoot, "opensteamtool", "main.log")
	return readLastLines(mainLog, n)
}

func (o *OST) PinSupportedClient(ctx context.Context) error {
	if o.steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	if err := o.StopSteam(ctx); err != nil {
		return err
	}

	body, status, _, err := httpGetBytes(ctx, o.httpClient, o.versionsURL)
	if err != nil || status != http.StatusOK {
		return errors.New("no se pudo consultar la lista de versiones soportadas de OpenSteamTool")
	}
	candidates, err := SelectOSTTargetBuilds(body)
	if err != nil {
		return err
	}

	// Patterns are cheap to check (one small GET per candidate); only for the newest
	// candidate that has them do we walk the SteamTracking history to find its manifest.
	var target OSTBuildEntry
	foundPatterns := false
	for _, cand := range candidates {
		cOK, cNet := o.patternExists(ctx, "steamclient", cand.SteamClientHash)
		uOK, uNet := o.patternExists(ctx, "steamui", cand.SteamUIHash)
		if cNet || uNet || !cOK || !uOK {
			continue
		}
		target = cand
		foundPatterns = true
		break
	}
	if !foundPatterns {
		return errors.New("no se encontró ninguna versión estable de Steam con patrones publicados para OpenSteamTool")
	}
	index, err := FetchWin64ManifestIndex(ctx, o.httpClient, o.commitsURL, o.rawBaseURL, 6)
	if err != nil {
		return err
	}
	manifest, err := FetchWin64Manifest(ctx, o.httpClient, o.rawBaseURL, index, target.Build)
	if err != nil {
		return err
	}
	if len(manifest) == 0 {
		return errors.New("no se encontró ninguna versión estable de Steam con patrones y manifest disponibles")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("no se pudo abrir servidor local temporal: %w", err)
	}
	srv := &http.Server{Handler: NewManifestProxyHandler(manifest)}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	overrideURL := fmt.Sprintf("http://%s", ln.Addr().String())
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := steam.RunAndWait(
		runCtx,
		o.steamRoot,
		nil,
		"-forcesteamupdate",
		"-forcepackagedownload",
		"-overridepackageurl", overrideURL,
		"-exitsteam",
	); err != nil {
		return fmt.Errorf("falló la actualización controlada de Steam: %w", err)
	}

	actualVer := steam.BuildVersion(o.steamRoot)
	if actualVer != target.Build {
		return fmt.Errorf("Steam terminó en la compilación %q en lugar de %q", actualVer, target.Build)
	}
	if err := SetFreeze(o.steamRoot, o.appDir, true); err != nil {
		return fmt.Errorf("se cambió la versión de Steam pero falló el bloqueo de actualizaciones: %w", err)
	}
	return nil
}
