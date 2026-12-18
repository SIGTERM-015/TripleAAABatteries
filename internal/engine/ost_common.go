package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/steam"
)

const (
	ostVersion              = "1.5.8"
	ostDownloadURL          = "https://github.com/huanyuejue/OpenSteamTool/releases/download/1.5.8/OpenSteamTool-1.5.8-Release.zip"
	ostVersionsURL          = "https://raw.githubusercontent.com/huanyuejue/steam-monitor/main/pattern/versions.json"
	ostPatternBaseURL       = "https://raw.githubusercontent.com/huanyuejue/steam-monitor/main/pattern"
	steamTrackingCommitsURL = "https://api.github.com/repos/SteamTracking/SteamTracking/commits?path=ClientManifest/steam_client_win64&per_page=100"
	steamTrackingRawBaseURL = "https://raw.githubusercontent.com/SteamTracking/SteamTracking"
)

var ostDLLNames = []string{
	"OpenSteamTool.dll",
	"dwmapi.dll",
	"xinput1_4.dll",
}

// OSTBuildEntry represents one candidate build from steam-monitor's pattern/versions.json.
type OSTBuildEntry struct {
	Build           string
	BuildNum        int64
	Channel         string
	SteamClientHash string
	SteamUIHash     string
}

type rawOSTVersionEntry struct {
	Channel       string `json:"channel"`
	SteamClient64 string `json:"steamclient64.dll"`
	SteamUIUpper  string `json:"SteamUI.dll"`
	SteamUILower  string `json:"steamui.dll"`
}

// SelectOSTTargetBuilds parses pattern/versions.json and returns all "stable" builds
// that have both steamclient64.dll and SteamUI.dll hashes, sorted highest build first.
func SelectOSTTargetBuilds(data []byte) ([]OSTBuildEntry, error) {
	var raw map[string]rawOSTVersionEntry
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("no se pudo analizar versions.json: %w", err)
	}
	var out []OSTBuildEntry
	for buildStr, entry := range raw {
		if !strings.EqualFold(strings.TrimSpace(entry.Channel), "stable") {
			continue
		}
		clientHash := strings.ToLower(strings.TrimSpace(entry.SteamClient64))
		uiHash := strings.ToLower(strings.TrimSpace(entry.SteamUIUpper))
		if uiHash == "" {
			uiHash = strings.ToLower(strings.TrimSpace(entry.SteamUILower))
		}
		if clientHash == "" || uiHash == "" {
			continue
		}
		num, err := strconv.ParseInt(strings.TrimSpace(buildStr), 10, 64)
		if err != nil {
			continue
		}
		out = append(out, OSTBuildEntry{
			Build:           strings.TrimSpace(buildStr),
			BuildNum:        num,
			Channel:         "stable",
			SteamClientHash: clientHash,
			SteamUIHash:     uiHash,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].BuildNum > out[j].BuildNum
	})
	return out, nil
}

// ParseNextLink extracts the URL with rel="next" from an HTTP Link header.
func ParseNextLink(header string) string {
	for _, part := range strings.Split(header, ",") {
		segs := strings.Split(part, ";")
		if len(segs) < 2 {
			continue
		}
		urlPart := strings.TrimSpace(segs[0])
		if !strings.HasPrefix(urlPart, "<") || !strings.HasSuffix(urlPart, ">") {
			continue
		}
		for _, attr := range segs[1:] {
			if strings.EqualFold(strings.TrimSpace(attr), `rel="next"`) {
				return urlPart[1 : len(urlPart)-1]
			}
		}
	}
	return ""
}

// Win64ManifestIndex maps Steam build versions to the SteamTracking commit SHA whose
// ClientManifest/steam_client_win64 declares that version. Walking the commit history once
// (following Link rel="next", up to 100 commits per page) avoids re-walking it per candidate.
type Win64ManifestIndex map[string]string

// FetchWin64ManifestIndex lists recent SteamTracking commits and reads each commit's win64
// manifest version. Manifests that can no longer be fetched are skipped.
//
// A non-nil error means the listing itself failed (network, rate limit): callers should
// surface it instead of reporting "no compatible build found".
func FetchWin64ManifestIndex(ctx context.Context, client *http.Client, commitsURL, rawBaseURL string, maxPages int) (Win64ManifestIndex, error) {
	index := make(Win64ManifestIndex)
	nextURL := commitsURL
	rawBase := strings.TrimRight(rawBaseURL, "/")

	for page := 0; page < maxPages && nextURL != ""; page++ {
		body, status, headers, err := httpGetBytes(ctx, client, nextURL)
		if err != nil {
			return nil, fmt.Errorf("error consultando commits de SteamTracking: %w", err)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("GitHub devolvió HTTP %d consultando SteamTracking", status)
		}
		var commits []struct {
			SHA string `json:"sha"`
		}
		if err := json.Unmarshal(body, &commits); err != nil {
			return nil, fmt.Errorf("respuesta inválida de commits de SteamTracking: %w", err)
		}
		for _, c := range commits {
			if c.SHA == "" {
				continue
			}
			manifestURL := fmt.Sprintf("%s/%s/ClientManifest/steam_client_win64", rawBase, c.SHA)
			mBytes, mStatus, _, err := httpGetBytes(ctx, client, manifestURL)
			if err != nil || mStatus != http.StatusOK {
				continue
			}
			ver, err := steam.ParseManifestVersion(mBytes)
			if err != nil || ver == "" {
				continue
			}
			if _, seen := index[ver]; !seen {
				index[ver] = c.SHA
			}
		}
		nextURL = ParseNextLink(headers.Get("Link"))
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("no se pudo leer ningún manifest win64 de SteamTracking (GitHub respondió %d páginas)", maxPages)
	}
	return index, nil
}

// FetchWin64Manifest downloads the win64 manifest pinned by index for targetVersion.
func FetchWin64Manifest(ctx context.Context, client *http.Client, rawBaseURL string, index Win64ManifestIndex, targetVersion string) ([]byte, error) {
	sha, ok := index[targetVersion]
	if !ok {
		return nil, fmt.Errorf("no se encontró el manifest win64 para la compilación %s", targetVersion)
	}
	manifestURL := fmt.Sprintf("%s/%s/ClientManifest/steam_client_win64", strings.TrimRight(rawBaseURL, "/"), sha)
	mBytes, status, _, err := httpGetBytes(ctx, client, manifestURL)
	if err != nil {
		return nil, fmt.Errorf("error descargando manifest win64 de SteamTracking: %w", err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("GitHub devolvió HTTP %d descargando el manifest win64", status)
	}
	return mBytes, nil
}

// FindWin64Manifest returns the raw win64 manifest whose "version" equals targetVersion.
func FindWin64Manifest(ctx context.Context, client *http.Client, commitsURL, rawBaseURL, targetVersion string) ([]byte, error) {
	index, err := FetchWin64ManifestIndex(ctx, client, commitsURL, rawBaseURL, 10)
	if err != nil {
		return nil, err
	}
	return FetchWin64Manifest(ctx, client, rawBaseURL, index, targetVersion)
}

// NewManifestProxyHandler returns the temporary localhost HTTP handler used for Windows Steam downgrade:
// /steam_client_win64 serves the pinned manifest, and every other path redirects 302 to Steam's CDN.
func NewManifestProxyHandler(manifest []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/steam_client_win64" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(manifest)
			return
		}
		target := "https://client-update.steamstatic.com" + r.URL.Path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
	})
}

type tomlSection struct {
	name  string // "" for root
	lines []string
}

// tomlBracketDelta counts how many array/table brackets open or close in a single line,
// ignoring brackets inside quoted strings and comments. TOML arrays and inline tables
// that span several lines are kept together with this.
func tomlBracketDelta(line string) int {
	delta := 0
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '#':
			return delta
		case '"', '\'':
			quote = c
		case '[', '{':
			delta++
		case ']', '}':
			delta--
		}
	}
	return delta
}

// tomlKeyValue extracts the key of a top-level `key = ...` line, or "" when the line is not one.
func tomlKeyValue(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "[") {
		return ""
	}
	eq := strings.IndexByte(trimmed, '=')
	if eq <= 0 {
		return ""
	}
	return strings.TrimSpace(trimmed[:eq])
}

// tomlLogicalLines groups physical lines into logical statements, keeping multi-line
// arrays / inline tables joined to the `key =` line that opened them.
func tomlLogicalLines(input string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	for _, raw := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if cur.Len() == 0 && strings.TrimSpace(raw) == "" {
			continue
		}
		if cur.Len() > 0 {
			cur.WriteByte('\n')
		}
		cur.WriteString(raw)
		depth += tomlBracketDelta(raw)
		if depth <= 0 {
			out = append(out, cur.String())
			cur.Reset()
			depth = 0
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func parseTOMLSections(input string) []tomlSection {
	if strings.TrimSpace(input) == "" {
		return nil
	}
	var sections []tomlSection
	idxByName := make(map[string]int)
	seenKeys := make(map[string]map[string]bool)

	ensureSec := func(name string) int {
		if idx, ok := idxByName[name]; ok {
			return idx
		}
		idx := len(sections)
		sections = append(sections, tomlSection{name: name})
		idxByName[name] = idx
		seenKeys[name] = make(map[string]bool)
		return idx
	}

	curIdx := -1
	for _, raw := range tomlLogicalLines(input) {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "[") && !strings.HasPrefix(trimmed, "[[") {
			if closeIdx := strings.IndexByte(trimmed, ']'); closeIdx > 1 {
				secName := strings.TrimSpace(trimmed[1:closeIdx])
				curIdx = ensureSec(secName)
				continue
			}
		}
		if curIdx < 0 {
			curIdx = ensureSec("")
		}
		secName := sections[curIdx].name
		if k := tomlKeyValue(trimmed); k != "" {
			if seenKeys[secName][k] {
				// Deduplicate duplicate keys in existing broken TOML.
				continue
			}
			seenKeys[secName][k] = true
		}
		sections[curIdx].lines = append(sections[curIdx].lines, raw)
	}
	return sections
}

func setTOMLKey(sections *[]tomlSection, secName, key, val string) {
	secIdx := -1
	for i := range *sections {
		if (*sections)[i].name == secName {
			secIdx = i
			break
		}
	}
	if secIdx < 0 {
		*sections = append(*sections, tomlSection{name: secName})
		secIdx = len(*sections) - 1
	}
	sec := &(*sections)[secIdx]
	rendered := fmt.Sprintf("%s = %s", key, val)
	for i, raw := range sec.lines {
		if tomlKeyValue(raw) == key {
			sec.lines[i] = rendered
			return
		}
	}
	sec.lines = append(sec.lines, rendered)
}

func removeTOMLKey(sections *[]tomlSection, secName, key string) {
	for i := range *sections {
		if (*sections)[i].name != secName {
			continue
		}
		var kept []string
		for _, raw := range (*sections)[i].lines {
			if tomlKeyValue(raw) == key {
				continue
			}
			kept = append(kept, raw)
		}
		(*sections)[i].lines = kept
	}
}

// RenderOSTConfig merges our managed OpenSteamTool keys into an existing opensteamtool.toml
// while preserving unrelated sections/keys and guaranteeing valid TOML with no duplicate keys.
func RenderOSTConfig(existing string, enabledAppIDs []int) string {
	sections := parseTOMLSections(existing)
	ids := dedupSortedInts(enabledAppIDs)
	idParts := make([]string, len(ids))
	for i, id := range ids {
		idParts[i] = strconv.Itoa(id)
	}
	appIDsValue := "[" + strings.Join(idParts, ", ") + "]"

	setTOMLKey(&sections, "log", "level", `"info"`)
	setTOMLKey(&sections, "presence", "display", `"spacewar"`)
	setTOMLKey(&sections, "family_share", "enabled", "true")
	setTOMLKey(&sections, "family_share", "appids", appIDsValue)

	return formatTOMLSections(sections)
}

// StripOSTManagedKeys removes our managed keys from opensteamtool.toml on uninstall,
// returning empty string if no other keys remain.
func StripOSTManagedKeys(existing string) string {
	sections := parseTOMLSections(existing)
	removeTOMLKey(&sections, "log", "level")
	removeTOMLKey(&sections, "presence", "display")
	removeTOMLKey(&sections, "family_share", "enabled")
	removeTOMLKey(&sections, "family_share", "appids")

	var kept []tomlSection
	for _, sec := range sections {
		hasContent := false
		for _, line := range sec.lines {
			t := strings.TrimSpace(line)
			if t != "" && !strings.HasPrefix(t, "#") {
				hasContent = true
				break
			}
		}
		if hasContent {
			kept = append(kept, sec)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return formatTOMLSections(kept)
}

func formatTOMLSections(sections []tomlSection) string {
	var blocks []string
	for _, sec := range sections {
		if len(sec.lines) == 0 && sec.name == "" {
			continue
		}
		var b strings.Builder
		if sec.name != "" {
			b.WriteString("[")
			b.WriteString(sec.name)
			b.WriteString("]\n")
		}
		for _, l := range sec.lines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		blocks = append(blocks, strings.TrimRight(b.String(), "\n"))
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}
