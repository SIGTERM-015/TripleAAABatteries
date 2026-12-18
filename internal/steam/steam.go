package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// InstalledGame represents a Steam game discovered from an appmanifest_*.acf file.
type InstalledGame struct {
	AppID      int
	Name       string
	StateFlags int
	SizeOnDisk int64
	Installed  bool
}

// ParseVDF parses Steam's text KeyValues (VDF/ACF) format into a nested map.
// Values are either string or map[string]any. Keys retain their original casing.
func ParseVDF(data []byte) (map[string]any, error) {
	tokens, err := tokenizeVDF(string(data))
	if err != nil {
		return nil, err
	}
	pos := 0
	root, err := parseVDFObject(tokens, &pos, false)
	if err != nil {
		return nil, err
	}
	return root, nil
}

type vdfTokenKind int

const (
	tokString vdfTokenKind = iota
	tokLBrace
	tokRBrace
)

type vdfToken struct {
	kind vdfTokenKind
	val  string
}

func tokenizeVDF(input string) ([]vdfToken, error) {
	var tokens []vdfToken
	n := len(input)
	i := 0
	// Strip UTF-8 BOM if present.
	if strings.HasPrefix(input, "\xef\xbb\xbf") {
		i = 3
	}
	for i < n {
		c := input[i]
		// Whitespace
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		// Line comment
		if c == '/' && i+1 < n && input[i+1] == '/' {
			i += 2
			for i < n && input[i] != '\n' {
				i++
			}
			continue
		}
		if c == '{' {
			tokens = append(tokens, vdfToken{kind: tokLBrace, val: "{"})
			i++
			continue
		}
		if c == '}' {
			tokens = append(tokens, vdfToken{kind: tokRBrace, val: "}"})
			i++
			continue
		}
		if c == '"' {
			i++
			var sb strings.Builder
			closed := false
			for i < n {
				ch := input[i]
				if ch == '\\' && i+1 < n {
					next := input[i+1]
					switch next {
					case '"', '\\':
						sb.WriteByte(next)
						i += 2
						continue
					case 'n':
						sb.WriteByte('\n')
						i += 2
						continue
					case 't':
						sb.WriteByte('\t')
						i += 2
						continue
					}
				}
				if ch == '"' {
					i++
					closed = true
					break
				}
				sb.WriteByte(ch)
				i++
			}
			if !closed {
				return nil, fmt.Errorf("cadena VDF sin cerrar")
			}
			tokens = append(tokens, vdfToken{kind: tokString, val: sb.String()})
			continue
		}
		// Unquoted token
		start := i
		for i < n {
			ch := input[i]
			if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '{' || ch == '}' || ch == '"' {
				break
			}
			i++
		}
		tokens = append(tokens, vdfToken{kind: tokString, val: input[start:i]})
	}
	return tokens, nil
}

func parseVDFObject(tokens []vdfToken, pos *int, expectClose bool) (map[string]any, error) {
	obj := make(map[string]any)
	for *pos < len(tokens) {
		tok := tokens[*pos]
		if tok.kind == tokRBrace {
			if !expectClose {
				return nil, fmt.Errorf("llave de cierre '}' inesperada en VDF")
			}
			*pos++
			return obj, nil
		}
		if tok.kind != tokString {
			return nil, fmt.Errorf("se esperaba una clave en VDF, se encontró %q", tok.val)
		}
		key := tok.val
		*pos++
		if *pos >= len(tokens) {
			return nil, fmt.Errorf("clave VDF %q sin valor", key)
		}
		valTok := tokens[*pos]
		switch valTok.kind {
		case tokString:
			obj[key] = valTok.val
			*pos++
		case tokLBrace:
			*pos++
			child, err := parseVDFObject(tokens, pos, true)
			if err != nil {
				return nil, err
			}
			obj[key] = child
		default:
			return nil, fmt.Errorf("valor inesperado %q para la clave VDF %q", valTok.val, key)
		}
	}
	if expectClose {
		return nil, fmt.Errorf("bloque VDF sin cerrar")
	}
	return obj, nil
}

func lookupMapCI(m map[string]any, key string) (map[string]any, bool) {
	if v, ok := m[key]; ok {
		if sub, ok := v.(map[string]any); ok {
			return sub, true
		}
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			if sub, ok := v.(map[string]any); ok {
				return sub, true
			}
		}
	}
	return nil, false
}

func lookupStringCI(m map[string]any, key string) (string, bool) {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s, true
		}
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			if s, ok := v.(string); ok {
				return s, true
			}
		}
	}
	return "", false
}

// ParseLibraryFolders extracts library folder paths from a libraryfolders.vdf payload.
func ParseLibraryFolders(data []byte) ([]string, error) {
	root, err := ParseVDF(data)
	if err != nil {
		return nil, fmt.Errorf("error al leer libraryfolders.vdf: %w", err)
	}
	lf, ok := lookupMapCI(root, "libraryfolders")
	if !ok {
		return nil, fmt.Errorf("no se encontró el bloque libraryfolders")
	}
	seen := make(map[string]struct{})
	var paths []string
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if _, exists := seen[clean]; !exists {
			seen[clean] = struct{}{}
			paths = append(paths, clean)
		}
	}

	keys := make([]string, 0, len(lf))
	for k := range lf {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		if _, err := strconv.Atoi(k); err != nil {
			continue
		}
		switch val := lf[k].(type) {
		case string:
			addPath(val)
		case map[string]any:
			if p, ok := lookupStringCI(val, "path"); ok {
				addPath(p)
			}
		}
	}
	return paths, nil
}

// ParseAppManifest parses a Steam appmanifest_*.acf file.
func ParseAppManifest(data []byte) (InstalledGame, error) {
	root, err := ParseVDF(data)
	if err != nil {
		return InstalledGame{}, fmt.Errorf("error al leer appmanifest: %w", err)
	}
	appState, ok := lookupMapCI(root, "AppState")
	if !ok {
		return InstalledGame{}, fmt.Errorf("no se encontró el bloque AppState")
	}
	idStr, ok := lookupStringCI(appState, "appid")
	if !ok {
		return InstalledGame{}, fmt.Errorf("appmanifest sin appid")
	}
	appID, err := strconv.Atoi(strings.TrimSpace(idStr))
	if err != nil || appID <= 0 {
		return InstalledGame{}, fmt.Errorf("appid inválido en appmanifest: %q", idStr)
	}
	name, _ := lookupStringCI(appState, "name")
	stateStr, _ := lookupStringCI(appState, "StateFlags")
	stateFlags, _ := strconv.Atoi(strings.TrimSpace(stateStr))
	sizeStr, _ := lookupStringCI(appState, "SizeOnDisk")
	sizeOnDisk, _ := strconv.ParseInt(strings.TrimSpace(sizeStr), 10, 64)

	return InstalledGame{
		AppID:      appID,
		Name:       name,
		StateFlags: stateFlags,
		SizeOnDisk: sizeOnDisk,
		Installed:  (stateFlags & 4) != 0,
	}, nil
}

// ParseManifestVersion extracts the top-level "version" field from a Steam client manifest.
func ParseManifestVersion(data []byte) (string, error) {
	root, err := ParseVDF(data)
	if err != nil {
		return "", fmt.Errorf("error al leer manifest de Steam: %w", err)
	}
	if v, ok := lookupStringCI(root, "version"); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v), nil
	}
	for _, v := range root {
		sub, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if ver, ok := lookupStringCI(sub, "version"); ok && strings.TrimSpace(ver) != "" {
			return strings.TrimSpace(ver), nil
		}
	}
	return "", fmt.Errorf("no se encontró el campo version en el manifest de Steam")
}

// ParseFamilyGroupApps extracts AppIDs from a localconfig.vdf FamilyGroup block (best-effort).
func ParseFamilyGroupApps(data []byte) []int {
	root, err := ParseVDF(data)
	if err != nil {
		return nil
	}
	seen := make(map[int]struct{})
	var collect func(m map[string]any, insideFamily bool)
	collect = func(m map[string]any, insideFamily bool) {
		for k, v := range m {
			lk := strings.ToLower(k)
			isFamilyKey := insideFamily || strings.Contains(lk, "familygroup") || strings.Contains(lk, "family_group")
			switch typed := v.(type) {
			case map[string]any:
				if insideFamily {
					if id, err := strconv.Atoi(k); err == nil && id > 0 {
						seen[id] = struct{}{}
					}
				}
				collect(typed, isFamilyKey)
			case string:
				if insideFamily {
					if id, err := strconv.Atoi(k); err == nil && id > 0 {
						seen[id] = struct{}{}
					}
				}
			}
		}
	}
	collect(root, false)
	if len(seen) == 0 {
		return nil
	}
	ids := make([]int, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

// LibraryFolders returns all discovered Steam library paths (always including steamRoot if non-empty).
func LibraryFolders(steamRoot string) []string {
	if steamRoot == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		p = filepath.Clean(p)
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	add(steamRoot)

	candidates := []string{
		filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"),
		filepath.Join(steamRoot, "config", "libraryfolders.vdf"),
	}
	for _, c := range candidates {
		data, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		paths, err := ParseLibraryFolders(data)
		if err != nil {
			continue
		}
		for _, p := range paths {
			add(p)
		}
	}
	return out
}

// InstalledGames scans all Steam library folders for installed appmanifest_*.acf files.
func InstalledGames(steamRoot string) []InstalledGame {
	if steamRoot == "" {
		return nil
	}
	byID := make(map[int]InstalledGame)
	for _, lib := range LibraryFolders(steamRoot) {
		pattern := filepath.Join(lib, "steamapps", "appmanifest_*.acf")
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, m := range matches {
			data, err := os.ReadFile(m)
			if err != nil {
				continue
			}
			g, err := ParseAppManifest(data)
			if err != nil || !g.Installed {
				continue
			}
			byID[g.AppID] = g
		}
	}
	games := make([]InstalledGame, 0, len(byID))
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

// FamilyGroupAppIDs scans userdata/*/config/localconfig.vdf for FamilyGroup AppIDs (best-effort).
func FamilyGroupAppIDs(steamRoot string) []int {
	if steamRoot == "" {
		return nil
	}
	pattern := filepath.Join(steamRoot, "userdata", "*", "config", "localconfig.vdf")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	seen := make(map[int]struct{})
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		for _, id := range ParseFamilyGroupApps(data) {
			seen[id] = struct{}{}
		}
	}
	ids := make([]int, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

// BuildVersion reads the Steam client manifest for the current platform and returns its "version".
func BuildVersion(steamRoot string) string {
	if steamRoot == "" {
		return ""
	}
	data, err := os.ReadFile(ClientManifestPath(steamRoot))
	if err != nil {
		return ""
	}
	ver, err := ParseManifestVersion(data)
	if err != nil {
		return ""
	}
	return ver
}

// OpenGame launches steam://rungameid/<appid> via the OS URL handler.
func OpenGame(appID int) error {
	return OpenURL(fmt.Sprintf("steam://rungameid/%d", appID))
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
