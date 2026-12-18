package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

const (
	slsLatestReleaseURL  = "https://api.github.com/repos/AceSLS/SLSsteam/releases/latest"
	slsUpdatesYAMLURL    = "https://raw.githubusercontent.com/AceSLS/SLSsteam/refs/heads/main/res/updates.yaml"
	slsPinnedManifestURL = "https://raw.githubusercontent.com/Deadboy666/SteamTracking/headcrab/ClientManifest/steam_client_steamrt64"
	slsAssetMarker       = "x86_64-Any-release.7z"
	slsInstalledFileKey  = "SLSsteam.so"
)

// SLSsteam implements the Linux Engine backed by AceSLS/SLSsteam.
type SLSsteam struct {
	steamRoot        string
	appDir           string
	store            Store
	soPath           string
	templatePath     string
	configPath       string
	logPath          string
	latestReleaseURL string
	updatesYAMLURL   string
	pinnedManifest   string
	httpClient       *http.Client
	downloadClient   *http.Client
}

// NewSLSsteam builds a configured Linux SLSsteam engine instance.
func NewSLSsteam(steamRoot, appDir string, store Store) *SLSsteam {
	home, _ := os.UserHomeDir()
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" && home != "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	configHome := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if configHome == "" && home != "" {
		configHome = filepath.Join(home, ".config")
	}

	engineDir := filepath.Join(dataHome, "TripleAAABatteries", "engine")
	return &SLSsteam{
		steamRoot:        steamRoot,
		appDir:           appDir,
		store:            store,
		soPath:           filepath.Join(engineDir, "SLSsteam.so"),
		templatePath:     filepath.Join(engineDir, "config.yaml.tmpl"),
		configPath:       filepath.Join(configHome, "SLSsteam", "config.yaml"),
		logPath:          filepath.Join(home, ".SLSsteam.log"),
		latestReleaseURL: slsLatestReleaseURL,
		updatesYAMLURL:   slsUpdatesYAMLURL,
		pinnedManifest:   slsPinnedManifestURL,
		httpClient:       newHTTPClient(),
		downloadClient:   newDownloadClient(),
	}
}

func (s *SLSsteam) ID() string      { return "slssteam" }
func (s *SLSsteam) Name() string    { return "SLSsteam" }
func (s *SLSsteam) License() string { return "AGPL-3.0" }

func (s *SLSsteam) Installed() bool {
	return fileExists(s.soPath)
}

func (s *SLSsteam) InstalledVersion() string {
	if !s.Installed() {
		return ""
	}
	if s.store != nil {
		return s.store.EngineVersion()
	}
	return ""
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (s *SLSsteam) fetchLatestRelease(ctx context.Context) (githubRelease, error) {
	body, status, _, err := httpGetBytes(ctx, s.httpClient, s.latestReleaseURL)
	if err != nil {
		return githubRelease{}, fmt.Errorf("no se pudo consultar la última versión de SLSsteam: %w", err)
	}
	if status != http.StatusOK {
		return githubRelease{}, fmt.Errorf("GitHub devolvió HTTP %d al consultar SLSsteam", status)
	}
	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return githubRelease{}, fmt.Errorf("respuesta inválida de GitHub para SLSsteam: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return githubRelease{}, errors.New("la publicación de SLSsteam no incluye tag_name")
	}
	return rel, nil
}

func (s *SLSsteam) LatestVersion(ctx context.Context) (string, error) {
	rel, err := s.fetchLatestRelease(ctx)
	if err != nil {
		return "", err
	}
	return rel.TagName, nil
}

func (s *SLSsteam) Install(ctx context.Context) error {
	rel, err := s.fetchLatestRelease(ctx)
	if err != nil {
		return err
	}
	var assetURL string
	for _, a := range rel.Assets {
		if strings.Contains(a.Name, slsAssetMarker) {
			assetURL = a.BrowserDownloadURL
			break
		}
	}
	if assetURL == "" {
		return fmt.Errorf("no se encontró el archivo %s en la publicación %s de SLSsteam", slsAssetMarker, rel.TagName)
	}

	tmpArchive, err := downloadToTemp(ctx, s.downloadClient, assetURL, "slssteam-*.7z")
	if err != nil {
		return fmt.Errorf("no se pudo descargar SLSsteam: %w", err)
	}
	defer os.Remove(tmpArchive)

	soBytes, tmplBytes, err := ExtractSLSsteamArchive(tmpArchive)
	if err != nil {
		return err
	}

	if err := writeFileAtomic(s.soPath, soBytes, 0o755); err != nil {
		return fmt.Errorf("no se pudo instalar SLSsteam.so: %w", err)
	}
	if len(tmplBytes) > 0 {
		if err := writeFileAtomic(s.templatePath, tmplBytes, 0o644); err != nil {
			return fmt.Errorf("no se pudo guardar la plantilla de configuración de SLSsteam: %w", err)
		}
	}

	if s.store != nil {
		files := map[string]string{
			slsInstalledFileKey: sha256Bytes(soBytes),
		}
		if err := s.store.SetInstalledFiles(files); err != nil {
			return fmt.Errorf("no se pudo guardar el registro de archivos instalados: %w", err)
		}
		if err := s.store.SetEngineVersion(rel.TagName); err != nil {
			return fmt.Errorf("no se pudo guardar la versión instalada: %w", err)
		}
	}
	return nil
}

// ExtractSLSsteamArchive extracts bin/SLSsteam.so and res/config.yaml from a SLSsteam .7z archive.
func ExtractSLSsteamArchive(archivePath string) (soBytes []byte, configTemplate []byte, err error) {
	zr, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return nil, nil, fmt.Errorf("no se pudo abrir el archivo 7z de SLSsteam: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		switch {
		case name == "bin/SLSsteam.so" || strings.HasSuffix(name, "/bin/SLSsteam.so"):
			rc, err := f.Open()
			if err != nil {
				return nil, nil, fmt.Errorf("error extrayendo %s: %w", name, err)
			}
			soBytes, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("error leyendo %s: %w", name, err)
			}
		case name == "res/config.yaml" || strings.HasSuffix(name, "/res/config.yaml"):
			rc, err := f.Open()
			if err != nil {
				return nil, nil, fmt.Errorf("error extrayendo %s: %w", name, err)
			}
			configTemplate, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("error leyendo %s: %w", name, err)
			}
		}
	}
	if len(soBytes) == 0 {
		return nil, nil, errors.New("el archivo 7z de SLSsteam no contiene bin/SLSsteam.so")
	}
	return soBytes, configTemplate, nil
}

func (s *SLSsteam) Uninstall(ctx context.Context) error {
	if steam.IsRunning() {
		if err := s.StopSteam(ctx); err != nil {
			return err
		}
	}

	var recordedHash string
	if s.store != nil {
		recordedHash = s.store.InstalledFiles()[slsInstalledFileKey]
	}

	if fileExists(s.soPath) {
		if recordedHash != "" {
			actual, err := sha256File(s.soPath)
			if err != nil {
				return fmt.Errorf("no se pudo verificar SLSsteam.so antes de eliminar: %w", err)
			}
			if !strings.EqualFold(actual, recordedHash) {
				return errors.New("SLSsteam.so fue modificado externamente; no se eliminó por seguridad")
			}
		}
		if err := os.Remove(s.soPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no se pudo eliminar SLSsteam.so: %w", err)
		}
	}
	_ = os.Remove(s.templatePath)
	backup := filepath.Join(s.appDir, "SLSsteam-config.yaml.bak")
	if orig, err := os.ReadFile(backup); err == nil {
		_ = writeFileAtomic(s.configPath, orig, 0o644)
		_ = os.Remove(backup)
	} else {
		_ = os.Remove(s.configPath)
	}
	if err := restoreManifestBackup(s.steamRoot, s.appDir); err != nil {
		return err
	}
	if err := SetFreeze(s.steamRoot, s.appDir, false); err != nil {
		return fmt.Errorf("no se pudo desactivar el bloqueo de actualizaciones: %w", err)
	}

	if s.store != nil {
		if err := s.store.SetInstalledFiles(map[string]string{}); err != nil {
			return err
		}
		if err := s.store.SetEngineVersion(""); err != nil {
			return err
		}
	}
	return nil
}

func (s *SLSsteam) Apply(_ context.Context, enabledAppIDs []int) error {
	if _, err := os.Stat(s.configPath); err == nil {
		backup := filepath.Join(s.appDir, "SLSsteam-config.yaml.bak")
		if !fileExists(backup) {
			if orig, err := os.ReadFile(s.configPath); err == nil {
				_ = writeFileAtomic(backup, orig, 0o644)
			}
		}
	}
	tmpl := ""
	if data, err := os.ReadFile(s.templatePath); err == nil {
		tmpl = string(data)
	}
	rendered := RenderSLSsteamConfig(tmpl, enabledAppIDs)
	if err := writeFileAtomic(s.configPath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("no se pudo escribir la configuración de SLSsteam: %w", err)
	}
	return nil
}

func (s *SLSsteam) Compatible(ctx context.Context) (*bool, string) {
	yes, no := true, false
	if !s.Installed() {
		return &no, "SLSsteam no está instalado"
	}
	if s.steamRoot == "" {
		return nil, "no se encontró Steam"
	}
	clientPath := filepath.Join(s.steamRoot, "steamrt64", "steamclient.so")
	localHash, err := sha256File(clientPath)
	if err != nil {
		return nil, "no se encontró steamrt64/steamclient.so"
	}

	body, status, _, err := httpGetBytes(ctx, s.httpClient, s.updatesYAMLURL)
	if err != nil || status != http.StatusOK {
		return nil, "no se pudo comprobar"
	}

	ver := s.InstalledVersion()
	if ver == "" {
		return &no, "versión instalada desconocida"
	}

	hashesByVersion := ParseUpdatesYAML(body)
	allowed, ok := hashesByVersion[ver]
	if !ok {
		return &no, fmt.Sprintf("la versión %s no aparece en updates.yaml", ver)
	}
	for _, h := range allowed {
		if strings.EqualFold(h, localHash) {
			return &yes, "compatible con tu versión de Steam"
		}
	}
	return &no, "tu versión de Steam aún no está soportada por SLSsteam"
}

func (s *SLSsteam) StartSteam(_ context.Context, args ...string) error {
	if !s.Installed() {
		return errors.New("SLSsteam no está instalado")
	}
	return steam.Start(s.steamRoot, []string{"LD_AUDIT=" + s.soPath}, args...)
}

func (s *SLSsteam) StopSteam(ctx context.Context) error {
	return steam.Stop(ctx, s.steamRoot)
}

func (s *SLSsteam) LogTail(n int) []string {
	return readLastLines(s.logPath, n)
}

func (s *SLSsteam) PinSupportedClient(ctx context.Context) error {
	if s.steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	if !s.Installed() {
		return errors.New("instala SLSsteam antes de cambiar la versión de Steam")
	}
	if err := s.StopSteam(ctx); err != nil {
		return err
	}

	manifestPath := steam.ClientManifestPath(s.steamRoot)
	backupPath := filepath.Join(s.appDir, "steam_client_steamrt64.manifest.bak")
	if !fileExists(backupPath) && fileExists(manifestPath) {
		orig, err := os.ReadFile(manifestPath)
		if err != nil {
			return fmt.Errorf("no se pudo leer el manifest actual de Steam: %w", err)
		}
		if err := writeFileAtomic(backupPath, orig, 0o644); err != nil {
			return fmt.Errorf("no se pudo respaldar el manifest de Steam: %w", err)
		}
	}

	pinnedData, status, _, err := httpGetBytes(ctx, s.httpClient, s.pinnedManifest)
	if err != nil {
		return fmt.Errorf("no se pudo descargar el manifest fijado de Steam: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("error descargando manifest fijado de Steam (HTTP %d)", status)
	}
	if _, err := steam.ParseManifestVersion(pinnedData); err != nil {
		return fmt.Errorf("el manifest descargado no es válido: %w", err)
	}

	if err := writeFileAtomic(manifestPath, pinnedData, 0o644); err != nil {
		return fmt.Errorf("no se pudo escribir el manifest de Steam: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := steam.RunAndWait(
		runCtx,
		s.steamRoot,
		[]string{"LD_AUDIT=" + s.soPath},
		"-forcesteamupdate",
		"-forcepackagedownload",
		"-exitsteam",
	); err != nil {
		return fmt.Errorf("falló la actualización controlada de Steam: %w", err)
	}

	// The manifest we wrote is only a request; the proof is the steamclient.so Steam left on disk.
	ok, detail := s.Compatible(ctx)
	if ok == nil || !*ok {
		return fmt.Errorf("Steam no quedó en una versión compatible con SLSsteam (%s)", detail)
	}
	if err := SetFreeze(s.steamRoot, s.appDir, true); err != nil {
		return fmt.Errorf("Steam quedó en la versión compatible, pero falló el bloqueo de actualizaciones: %w", err)
	}
	return nil
}

// ParseUpdatesYAML parses SLSsteam's res/updates.yaml into a map of version/tag -> allowed 64-hex SHA-256 hashes.
func ParseUpdatesYAML(data []byte) map[string][]string {
	result := make(map[string][]string)
	norm := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	var currentKeys []string
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "SafeModeHashes:") {
			currentKeys = nil
			continue
		}
		if strings.HasPrefix(trimmed, "-") {
			if len(currentKeys) == 0 {
				continue
			}
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if idx := strings.IndexByte(val, '#'); idx >= 0 {
				val = strings.TrimSpace(val[:idx])
			}
			val = strings.Trim(val, `"'`)
			val = strings.ToLower(val)
			if isSHA256Hex(val) {
				for _, k := range currentKeys {
					result[k] = append(result[k], val)
				}
			}
			continue
		}
		// Version header line, e.g.: "  20261217170016: #tag 20261217170016"
		if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
			keyPart := strings.TrimSpace(trimmed[:colon])
			rest := strings.TrimSpace(trimmed[colon+1:])
			keyPart = strings.Trim(keyPart, `"'`)
			if keyPart == "" {
				currentKeys = nil
				continue
			}
			keys := []string{keyPart}
			if idx := strings.Index(rest, "#tag"); idx >= 0 {
				tagRest := strings.TrimSpace(rest[idx+len("#tag"):])
				if fields := strings.Fields(tagRest); len(fields) > 0 && fields[0] != keyPart {
					keys = append(keys, fields[0])
				}
			}
			currentKeys = keys
		}
	}
	return result
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// RenderSLSsteamConfig generates a complete, valid SLSsteam config.yaml starting from the
// release template (or an embedded full default template when empty).
func RenderSLSsteamConfig(template string, enabledAppIDs []int) string {
	src := strings.TrimSpace(template)
	if src == "" {
		src = defaultSLSsteamConfigTemplate
	}
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	scalars := map[string]string{
		"DisableFamilyShareLock": "yes",
		"SafeMode":               "yes",
		"API":                    "no",
		"NotifyInit":             "yes",
		"WarnHashMissmatch":      "no",
		"LogLevels":              "0xff",
	}
	seenScalar := make(map[string]bool, len(scalars))
	seenFakeAppIDs := false
	ids := dedupSortedInts(enabledAppIDs)

	var out []string
	skipIndented := false
	for _, line := range lines {
		if skipIndented {
			if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
				continue
			}
			skipIndented = false
		}

		// Top-level keys start at column 0 and are not comments.
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' && line[0] != '#' {
			if colon := strings.IndexByte(line, ':'); colon > 0 {
				key := strings.TrimSpace(line[:colon])
				if key == "FakeAppIds" {
					seenFakeAppIDs = true
					out = append(out, "FakeAppIds:")
					for _, id := range ids {
						out = append(out, fmt.Sprintf("  %d: 480", id))
					}
					skipIndented = true
					continue
				}
				if val, ok := scalars[key]; ok {
					seenScalar[key] = true
					out = append(out, fmt.Sprintf("%s: %s", key, val))
					skipIndented = true
					continue
				}
			}
		}
		out = append(out, line)
	}

	// Ensure all required keys exist even if a custom/minimal template omitted them.
	orderedScalars := []string{
		"DisableFamilyShareLock",
		"SafeMode",
		"WarnHashMissmatch",
		"NotifyInit",
		"API",
		"LogLevels",
	}
	for _, k := range orderedScalars {
		if !seenScalar[k] {
			out = append(out, fmt.Sprintf("%s: %s", k, scalars[k]))
		}
	}
	if !seenFakeAppIDs {
		out = append(out, "FakeAppIds:")
		for _, id := range ids {
			out = append(out, fmt.Sprintf("  %d: 480", id))
		}
	}

	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

const defaultSLSsteamConfigTemplate = `DisableFamilyShareLock: yes
UseWhitelist: no
AppIds:
AdditionalApps:
DlcData:
AppTokens:
CDKeys:
FakeOffline:
FakeAppIds:
ManifestIds:
DepotBlacklist:
IdleStatus:
  AppId: 0
  Title: ""
GameTitles:
SubscriptionTimestamps:
DenuvoGames:
SteamIdOverride:
MaxSchemaTries: 10
LaunchOptions:
SafeMode: yes
WarnHashMissmatch: no
NotifyInit: yes
API: no
Plugins: no
DisableCloud: yes
DisableUpdates: yes
FakeName: ""
FakeEmail: ""
FakeWalletBalance: 0
LogLevels: 0xff
DumpClientInterfaces: no
ExtendedLogging: no
`
