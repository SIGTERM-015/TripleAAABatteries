//go:build linux

package steam

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DiscoverRoot locates the Steam installation root on Linux.
func DiscoverRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("STEAM_ROOT")); envRoot != "" {
		if resolved, err := filepath.EvalSymlinks(envRoot); err == nil && isDir(resolved) {
			return resolved
		}
		if isDir(envRoot) {
			return filepath.Clean(envRoot)
		}
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}

	candidates := []string{
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "root"),
	}
	for _, c := range candidates {
		if resolved, err := filepath.EvalSymlinks(c); err == nil && isDir(resolved) {
			return resolved
		}
		if isDir(c) {
			return filepath.Clean(c)
		}
	}
	return ""
}

// ClientManifestPath returns the path to the Linux steamrt64 client manifest.
func ClientManifestPath(steamRoot string) string {
	return filepath.Join(steamRoot, "package", "steam_client_steamrt64.manifest")
}

// IsRunning reports whether a process with comm "steam" is currently running.
func IsRunning() bool {
	return len(steamPIDs()) > 0
}

// IsEngineLoaded reports whether any running steam process has a mapping containing marker.
func IsEngineLoaded(marker string) bool {
	if marker == "" {
		return false
	}
	for _, pid := range steamPIDs() {
		data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "maps"))
		if err != nil {
			continue
		}
		if strings.Contains(string(data), marker) {
			return true
		}
	}
	return false
}

func steamPIDs() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(comm)) == "steam" {
			pids = append(pids, pid)
		}
	}
	return pids
}

func steamBinary(steamRoot string) string {
	if _, err := os.Stat("/usr/bin/steam"); err == nil {
		return "/usr/bin/steam"
	}
	if p, err := exec.LookPath("steam"); err == nil {
		return p
	}
	if steamRoot != "" {
		sh := filepath.Join(steamRoot, "steam.sh")
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	return "/usr/bin/steam"
}

// Start launches Steam detached with extraEnv appended to os.Environ().
func Start(steamRoot string, extraEnv []string, args ...string) error {
	bin := steamBinary(steamRoot)
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo iniciar Steam (%s): %w", bin, err)
	}
	_ = cmd.Process.Release()
	return nil
}

// RunAndWait runs Steam with extraEnv and args, waiting until it exits or ctx expires.
func RunAndWait(ctx context.Context, steamRoot string, extraEnv []string, args ...string) error {
	bin := steamBinary(steamRoot)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if msg != "" {
			return fmt.Errorf("Steam terminó con error: %w (%s)", err, msg)
		}
		return fmt.Errorf("Steam terminó con error: %w", err)
	}
	return nil
}

// Stop sends "steam -shutdown" and waits up to 60 seconds for Steam to exit.
func Stop(ctx context.Context, steamRoot string) error {
	if !IsRunning() {
		return nil
	}
	bin := steamBinary(steamRoot)
	cmd := exec.CommandContext(ctx, bin, "-shutdown")
	_ = cmd.Start()
	if cmd.Process != nil {
		go func() { _ = cmd.Wait() }()
	}

	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		if !IsRunning() {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("se canceló el cierre de Steam: %w", ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("Steam no se cerró tras 60 segundos")
		case <-ticker.C:
		}
	}
}

// OpenURL opens a URL using xdg-open in the background.
func OpenURL(u string) error {
	cmd := exec.Command("xdg-open", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo abrir %s con xdg-open: %w", u, err)
	}
	_ = cmd.Process.Release()
	return nil
}
