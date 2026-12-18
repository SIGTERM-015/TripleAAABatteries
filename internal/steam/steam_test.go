package steam

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseLibraryFolders(t *testing.T) {
	vdf := `
// Steam library folders
"libraryfolders"
{
	"0"
	{
		"path"		"/home/user/.local/share/Steam"
		"label"		""
		"apps"
		{
			"1422450"		"28100000000"
		}
	}
	"1"
	{
		"path"		"/mnt/games/SteamLibrary"
	}
}
`
	got, err := ParseLibraryFolders([]byte(vdf))
	if err != nil {
		t.Fatalf("ParseLibraryFolders returned error: %v", err)
	}
	want := []string{"/home/user/.local/share/Steam", "/mnt/games/SteamLibrary"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseLibraryFolders = %#v, want %#v", got, want)
	}
}

func TestParseLibraryFoldersLegacy(t *testing.T) {
	vdf := `
"LibraryFolders"
{
	"TimeNextStatsReport"		"1700000000"
	"1"		"/games/lib1"
	"2"		"/games/lib2"
}
`
	got, err := ParseLibraryFolders([]byte(vdf))
	if err != nil {
		t.Fatalf("ParseLibraryFolders legacy error: %v", err)
	}
	want := []string{"/games/lib1", "/games/lib2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseLibraryFolders = %#v, want %#v", got, want)
	}
}

func TestParseAppManifest(t *testing.T) {
	acf := `
"AppState"
{
	"appid"		"1422450"
	"Universe"		"1"
	"name"		"Deadlock"
	"StateFlags"		"4"
	"SizeOnDisk"		"28123456789"
}
`
	got, err := ParseAppManifest([]byte(acf))
	if err != nil {
		t.Fatalf("ParseAppManifest error: %v", err)
	}
	want := InstalledGame{
		AppID:      1422450,
		Name:       "Deadlock",
		StateFlags: 4,
		SizeOnDisk: 28123456789,
		Installed:  true,
	}
	if got != want {
		t.Fatalf("ParseAppManifest = %#v, want %#v", got, want)
	}

	downloading := `
"AppState"
{
	"appid"		"730"
	"name"		"Counter-Strike 2"
	"StateFlags"		"1026"
	"SizeOnDisk"		"0"
}
`
	got2, err := ParseAppManifest([]byte(downloading))
	if err != nil {
		t.Fatalf("ParseAppManifest downloading error: %v", err)
	}
	if got2.Installed {
		t.Fatalf("expected StateFlags=1026 to be Installed=false, got true")
	}
}

func TestParseManifestVersion(t *testing.T) {
	linuxManifest := `
"steamrt64"
{
	"version"		"1797451042"
	"tenfoot_images_all"
	{
		"file"		"tenfoot_images_all.zip"
	}
}
`
	ver, err := ParseManifestVersion([]byte(linuxManifest))
	if err != nil {
		t.Fatalf("ParseManifestVersion(linux) error: %v", err)
	}
	if ver != "1797451042" {
		t.Fatalf("version = %q, want %q", ver, "1797451042")
	}

	winManifest := `
"win64"
{
	"version"		"1788652215"
}
`
	verWin, err := ParseManifestVersion([]byte(winManifest))
	if err != nil {
		t.Fatalf("ParseManifestVersion(win) error: %v", err)
	}
	if verWin != "1788652215" {
		t.Fatalf("version = %q, want %q", verWin, "1788652215")
	}
}

func TestParseFamilyGroupApps(t *testing.T) {
	localConfig := `
"UserLocalConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"FamilyGroup"
				{
					"SharedApps"
					{
						"1422450"		"1"
						"570"		"1"
					}
				}
			}
		}
	}
}
`
	got := ParseFamilyGroupApps([]byte(localConfig))
	want := []int{570, 1422450}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseFamilyGroupApps = %#v, want %#v", got, want)
	}
}

func TestInstalledGamesAcrossLibraries(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "steam")
	lib2 := filepath.Join(tmp, "lib2")
	if err := os.MkdirAll(filepath.Join(root, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lib2, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}

	lf := `"libraryfolders" { "0" { "path" "` + filepath.ToSlash(root) + `" } "1" { "path" "` + filepath.ToSlash(lib2) + `" } }`
	if err := os.WriteFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"), []byte(lf), 0o644); err != nil {
		t.Fatal(err)
	}
	m1 := `"AppState" { "appid" "1422450" "name" "Deadlock" "StateFlags" "4" "SizeOnDisk" "100" }`
	m2 := `"AppState" { "appid" "413150" "name" "Stardew Valley" "StateFlags" "6" "SizeOnDisk" "200" }`
	m3 := `"AppState" { "appid" "999" "name" "NotInstalled" "StateFlags" "1026" "SizeOnDisk" "0" }`
	if err := os.WriteFile(filepath.Join(root, "steamapps", "appmanifest_1422450.acf"), []byte(m1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib2, "steamapps", "appmanifest_413150.acf"), []byte(m2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib2, "steamapps", "appmanifest_999.acf"), []byte(m3), 0o644); err != nil {
		t.Fatal(err)
	}

	got := InstalledGames(root)
	want := []InstalledGame{
		{AppID: 1422450, Name: "Deadlock", StateFlags: 4, SizeOnDisk: 100, Installed: true},
		{AppID: 413150, Name: "Stardew Valley", StateFlags: 6, SizeOnDisk: 200, Installed: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("InstalledGames = %#v, want %#v", got, want)
	}
}
