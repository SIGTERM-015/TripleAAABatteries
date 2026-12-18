//go:build windows

package steam

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// DiscoverRoot locates the Steam installation root on Windows.
func DiscoverRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("STEAM_ROOT")); envRoot != "" {
		p := filepath.Clean(filepath.FromSlash(envRoot))
		if isDir(p) {
			return p
		}
	}

	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if val, _, err := k.GetStringValue("SteamPath"); err == nil && strings.TrimSpace(val) != "" {
			p := filepath.Clean(filepath.FromSlash(strings.TrimSpace(val)))
			if isDir(p) {
				return p
			}
		}
	}

	candidates := []string{
		`C:\Program Files (x86)\Steam`,
		`C:\Program Files\Steam`,
	}
	for _, c := range candidates {
		if isDir(c) {
			return c
		}
	}
	return ""
}

// ClientManifestPath returns the path to the Windows win64 client manifest.
func ClientManifestPath(steamRoot string) string {
	return filepath.Join(steamRoot, "package", "steam_client_win64.manifest")
}

// IsRunning reports whether steam.exe is currently running on Windows.
func IsRunning() bool {
	return len(steamPIDs()) > 0
}

// IsEngineLoaded reports whether a running steam.exe has a loaded module matching marker.
func IsEngineLoaded(marker string) bool {
	if marker == "" {
		return false
	}
	lowerMarker := strings.ToLower(marker)
	for _, pid := range steamPIDs() {
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
		if err != nil {
			continue
		}
		var me windows.ModuleEntry32
		me.Size = uint32(unsafe.Sizeof(me))
		if err := windows.Module32First(snap, &me); err == nil {
			for {
				name := strings.ToLower(windows.UTF16ToString(me.Module[:]))
				exePath := strings.ToLower(windows.UTF16ToString(me.ExePath[:]))
				if strings.Contains(name, lowerMarker) || strings.Contains(exePath, lowerMarker) {
					_ = windows.CloseHandle(snap)
					return true
				}
				if err := windows.Module32Next(snap, &me); err != nil {
					break
				}
			}
		}
		_ = windows.CloseHandle(snap)
	}
	return false
}

func steamPIDs() []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	var pids []uint32
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, "steam.exe") {
			pids = append(pids, pe.ProcessID)
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return pids
}

func steamExe(steamRoot string) string {
	if steamRoot != "" {
		return filepath.Join(steamRoot, "steam.exe")
	}
	return "steam.exe"
}

// Start launches steam.exe detached with optional extraEnv and args.
func Start(steamRoot string, extraEnv []string, args ...string) error {
	bin := steamExe(steamRoot)
	cmd := exec.Command(bin, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.SysProcAttr = &windows.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo iniciar Steam (%s): %w", bin, err)
	}
	_ = cmd.Process.Release()
	return nil
}

// RunAndWait runs steam.exe and waits for it to exit or ctx to expire.
func RunAndWait(ctx context.Context, steamRoot string, extraEnv []string, args ...string) error {
	bin := steamExe(steamRoot)
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.WaitDelay = 10 * time.Second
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

// Stop sends "steam.exe -shutdown" and waits up to 60 seconds for Steam to exit.
func Stop(ctx context.Context, steamRoot string) error {
	if !IsRunning() {
		return nil
	}
	bin := steamExe(steamRoot)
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

// OpenURL opens a URL using rundll32 url.dll,FileProtocolHandler.
func OpenURL(u string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo abrir %s: %w", u, err)
	}
	_ = cmd.Process.Release()
	return nil
}
