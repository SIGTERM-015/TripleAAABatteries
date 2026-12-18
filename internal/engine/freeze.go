package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	freezeKeyInhibit    = "BootStrapperInhibitAll"
	freezeValInhibit    = "enable"
	freezeKeySelfUpdate = "BootStrapperForceSelfUpdate"
	freezeValSelfUpdate = "disable"
	freezeStateFileName = "steam.cfg.state.json"
)

type freezeBackupState struct {
	Existed bool   `json:"existed"`
	Content string `json:"content"`
}

// IsFrozen reports whether <steamRoot>/steam.cfg has both update-freeze keys set.
func IsFrozen(steamRoot string) bool {
	if steamRoot == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(steamRoot, "steam.cfg"))
	if err != nil {
		return false
	}
	var hasInhibit, hasSelfUpdate bool
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if strings.EqualFold(k, freezeKeyInhibit) && strings.EqualFold(v, freezeValInhibit) {
			hasInhibit = true
		}
		if strings.EqualFold(k, freezeKeySelfUpdate) && strings.EqualFold(v, freezeValSelfUpdate) {
			hasSelfUpdate = true
		}
	}
	return hasInhibit && hasSelfUpdate
}

// SetFreeze enables or disables the Steam client update freeze via <steamRoot>/steam.cfg,
// keeping a backup of the pre-existing file state inside appDir.
func SetFreeze(steamRoot, appDir string, enabled bool) error {
	if steamRoot == "" {
		return errors.New("no se encontró la carpeta de Steam")
	}
	cfgPath := filepath.Join(steamRoot, "steam.cfg")
	statePath := filepath.Join(appDir, freezeStateFileName)

	if enabled {
		// Record pre-freeze state only once so repeated enables preserve the original file.
		if !fileExists(statePath) {
			var st freezeBackupState
			if data, err := os.ReadFile(cfgPath); err == nil {
				st.Existed = true
				st.Content = string(data)
			} else if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("no se pudo leer steam.cfg actual: %w", err)
			}
			encoded, err := json.MarshalIndent(st, "", "  ")
			if err != nil {
				return err
			}
			if err := writeFileAtomic(statePath, encoded, 0o644); err != nil {
				return fmt.Errorf("no se pudo guardar la copia de seguridad de steam.cfg: %w", err)
			}
		}

		existing := ""
		if data, err := os.ReadFile(cfgPath); err == nil {
			existing = string(data)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no se pudo leer steam.cfg: %w", err)
		}

		updated := applyFreezeLines(existing)
		if err := writeFileAtomic(cfgPath, []byte(updated), 0o644); err != nil {
			return fmt.Errorf("no se pudo escribir steam.cfg: %w", err)
		}
		return nil
	}

	// Disable freeze: restore backup state if present.
	if data, err := os.ReadFile(statePath); err == nil {
		var st freezeBackupState
		if err := json.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("copia de seguridad de steam.cfg dañada: %w", err)
		}
		if st.Existed {
			if err := writeFileAtomic(cfgPath, []byte(st.Content), 0o644); err != nil {
				return fmt.Errorf("no se pudo restaurar steam.cfg: %w", err)
			}
		} else {
			if err := os.Remove(cfgPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("no se pudo eliminar steam.cfg: %w", err)
			}
		}
		_ = os.Remove(statePath)
		return nil
	}

	// No backup state: remove only the two freeze lines from steam.cfg if present.
	data, err := os.ReadFile(cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo leer steam.cfg: %w", err)
	}
	stripped := stripFreezeLines(string(data))
	if strings.TrimSpace(stripped) == "" {
		if err := os.Remove(cfgPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no se pudo eliminar steam.cfg: %w", err)
		}
		return nil
	}
	if err := writeFileAtomic(cfgPath, []byte(stripped), 0o644); err != nil {
		return fmt.Errorf("no se pudo actualizar steam.cfg: %w", err)
	}
	return nil
}

func applyFreezeLines(existing string) string {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	var out []string
	var wroteInhibit, wroteSelfUpdate bool

	for _, raw := range strings.Split(norm, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			if len(out) > 0 {
				out = append(out, raw)
			}
			continue
		}
		if k, _, ok := strings.Cut(trimmed, "="); ok {
			key := strings.TrimSpace(k)
			if strings.EqualFold(key, freezeKeyInhibit) {
				if !wroteInhibit {
					out = append(out, freezeKeyInhibit+"="+freezeValInhibit)
					wroteInhibit = true
				}
				continue
			}
			if strings.EqualFold(key, freezeKeySelfUpdate) {
				if !wroteSelfUpdate {
					out = append(out, freezeKeySelfUpdate+"="+freezeValSelfUpdate)
					wroteSelfUpdate = true
				}
				continue
			}
		}
		out = append(out, raw)
	}

	// Trim trailing empty lines before appending missing freeze keys.
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if !wroteInhibit {
		out = append(out, freezeKeyInhibit+"="+freezeValInhibit)
	}
	if !wroteSelfUpdate {
		out = append(out, freezeKeySelfUpdate+"="+freezeValSelfUpdate)
	}
	return strings.Join(out, "\n") + "\n"
}

func stripFreezeLines(existing string) string {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	var out []string
	for _, raw := range strings.Split(norm, "\n") {
		trimmed := strings.TrimSpace(raw)
		if k, _, ok := strings.Cut(trimmed, "="); ok {
			key := strings.TrimSpace(k)
			if strings.EqualFold(key, freezeKeyInhibit) || strings.EqualFold(key, freezeKeySelfUpdate) {
				continue
			}
		}
		out = append(out, raw)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// restoreManifestBackup puts back the Steam client manifest saved before a downgrade, if any,
// and removes the backup. It is a no-op when no backup exists (never downgraded, or Windows
// where the client is downgraded through -overridepackageurl instead of a local manifest).
func restoreManifestBackup(steamRoot, appDir string) error {
	if steamRoot == "" {
		return nil
	}
	backupPath := filepath.Join(appDir, "steam_client_steamrt64.manifest.bak")
	data, err := os.ReadFile(backupPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no se pudo leer el respaldo del manifest de Steam: %w", err)
	}
	manifestPath := filepath.Join(steamRoot, "package", "steam_client_steamrt64.manifest")
	if err := writeFileAtomic(manifestPath, data, 0o644); err != nil {
		return fmt.Errorf("no se pudo restaurar el manifest de Steam: %w", err)
	}
	_ = os.Remove(backupPath)
	return nil
}
