//go:build !windows

package engine

import (
	"context"
	"errors"
)

var errOSTWindowsOnly = errors.New("solo disponible en Windows")

// OST is a non-Windows stub for OpenSteamTool.
type OST struct{}

// NewOST returns the non-Windows OpenSteamTool stub.
func NewOST(_, _ string, _ Store) *OST {
	return &OST{}
}

func (o *OST) ID() string                                    { return "ost" }
func (o *OST) Name() string                                  { return "OpenSteamTool" }
func (o *OST) License() string                               { return "GPL-3.0" }
func (o *OST) Installed() bool                               { return false }
func (o *OST) Install(context.Context) error                 { return errOSTWindowsOnly }
func (o *OST) Uninstall(context.Context) error               { return errOSTWindowsOnly }
func (o *OST) Apply(context.Context, []int) error            { return errOSTWindowsOnly }
func (o *OST) LatestVersion(context.Context) (string, error) { return ostVersion, nil }
func (o *OST) InstalledVersion() string                      { return "" }

// Compatible reports that the Windows engine is unavailable on this platform.
func (o *OST) Compatible(context.Context) (*bool, string) {
	no := false
	return &no, "solo disponible en Windows"
}

func (o *OST) StartSteam(context.Context, ...string) error { return errOSTWindowsOnly }
func (o *OST) StopSteam(context.Context) error             { return errOSTWindowsOnly }
func (o *OST) LogTail(int) []string                        { return []string{} }
func (o *OST) PinSupportedClient(context.Context) error    { return errOSTWindowsOnly }
