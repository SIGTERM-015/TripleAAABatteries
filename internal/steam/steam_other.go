//go:build !linux && !windows

package steam

import (
	"context"
	"errors"
	"path/filepath"
)

func DiscoverRoot() string { return "" }
func ClientManifestPath(steamRoot string) string {
	return filepath.Join(steamRoot, "package", "steam_client.manifest")
}
func IsRunning() bool                         { return false }
func IsEngineLoaded(string) bool              { return false }
func Start(string, []string, ...string) error { return errors.New("sistema operativo no soportado") }
func RunAndWait(context.Context, string, []string, ...string) error {
	return errors.New("sistema operativo no soportado")
}
func Stop(context.Context, string) error { return errors.New("sistema operativo no soportado") }
func OpenURL(string) error               { return errors.New("sistema operativo no soportado") }
