package visual

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// The id of the one mod of makeService's workspace.
const modID = "mod"

// makeService returns a Service for an open workspace of CK3 with one mod, and the folders of the
// game's files and of the mod. Each file is given by its relative path, and the textures that
// coatFiles names are there too.
func makeService(t *testing.T, vanilla, mod map[string]string) (service *Service, gameFolder, modFolder string) {
	t.Helper()

	home := t.TempDir()
	for _, variable := range []string{"HOME", "USERPROFILE", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(variable, home)
	}
	for _, variable := range []string{"TMP", "TMPDIR"} {
		t.Setenv(variable, filepath.Join(home, "tmp"))
	}

	installFolder, userDataFolder := filepath.Join(home, "Crusader Kings III"), filepath.Join(home, "user data")
	gameFolder, modFolder = filepath.Join(installFolder, "game"), filepath.Join(home, "mods", modID)
	writeFile(t, installFolder, "launcher/launcher-settings.json",
		fmt.Sprintf(`{"rawVersion": "1.0.0", "gameDataPath": %q}`, filepath.ToSlash(userDataFolder)))
	writeFile(t, installFolder, "binaries/ck3.exe", "")
	// Dumps newer than the game's program are current, and far smaller than the ones PMT ships.
	writeFile(t, userDataFolder, "logs/effects.log", "Effect Documentation:\n\n--------------------\n\nadd_gold - Adds gold\n")
	writeFile(t, modFolder, "descriptor.mod", "name=\"Arms\"\nsupported_version=\"1.0.*\"\n")
	for relativePath, text := range coatFiles {
		writeFile(t, gameFolder, relativePath, text)
	}
	for relativePath, text := range vanilla {
		writeFile(t, gameFolder, relativePath, text)
	}
	for relativePath, text := range mod {
		writeFile(t, modFolder, relativePath, text)
	}

	testApp := application.New(application.Options{})
	config := app.OpenConfig(testApp, filepath.Join(home, "pmt", "config.json"))
	err := config.Edit("", func(config *app.Config) error {
		config.Installs = []app.Install{{ID: "install", Game: install.CK3, Name: "CK3", Folder: installFolder}}
		config.Workspaces = []app.Workspace{{
			ID: "workspace", Name: "Arms", InstallID: "install", Mods: []app.Mod{{ID: modID, Folder: modFolder}},
		}}

		return nil
	})
	if err != nil {
		t.Fatalf("write the config: %v", err)
	}

	jobs := app.NewRunningJobs(testApp)
	folders := app.Folders{
		Config: filepath.Join(home, "pmt"), Cache: filepath.Join(home, "pmt", "cache"),
		Patches: filepath.Join(home, "pmt", "patches"), Trash: filepath.Join(home, "pmt", "trash"),
	}
	layout := app.NewService(testApp, config, jobs, folders, nil, app.DevVersion, "")
	opened := workspace.NewService(testApp, config, jobs, folders, layout, nil)
	t.Cleanup(func() {
		if err := opened.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
	})
	if err := opened.OpenWorkspace("workspace"); err != nil {
		t.Fatalf("OpenWorkspace() returned an error: %v", err)
	}

	return NewService(opened), gameFolder, modFolder
}

// coatPath is the file that most tests write a mod's coats in.
const coatPath = "common/coat_of_arms/coat_of_arms/a.txt"

// coatFiles are the files of the game that a coat is drawn from.
var coatFiles = map[string]string{
	"common/coat_of_arms/options/atlases.txt": "atlas = { tile_size = { 230 200 } }\natlas = { tile_size = { 88 88 } }\n",
	"common/named_colors/00.txt":              "colors = { red = { 1 0 0 } blue = { 0 0 1 } white = { 1 1 1 } }\n",
	"common/coat_of_arms/template_lists/00.txt": `
color_lists = { normal = { 5 = "red" 20 = "blue" special_selection = { trigger = { always = yes } 90 = "white" } } }
pattern_texture_lists = { patterns = { 1 = "pattern_bend.dds" 2 = "pattern_solid.dds" } }
`,
	"common/coat_of_arms/coat_of_arms/00.txt": `crown = {
	pattern = "pattern_bend.dds"
	color1 = "red"
	colored_emblem = { texture = "crown.dds" }
}
`,
	"common/defines/00.txt":                                   `NCoatOfArms = { DEFAULT_HOUSE_COA_FRAME_NAME = "house_frame" }`,
	"gfx/coat_of_arms/coa_mask_texture.dds":                   "",
	"gfx/coat_of_arms/patterns/pattern_bend.dds":              "",
	"gfx/coat_of_arms/patterns/pattern_solid.dds":             "",
	"gfx/coat_of_arms/colored_emblems/crown.dds":              "",
	"gfx/coat_of_arms/colored_emblems/lion.dds":               "",
	"gfx/coat_of_arms/colored_emblems/old/lion.dds":           "",
	"gfx/coat_of_arms/textured_emblems/shield.dds":            "",
	"gfx/interface/coat_of_arms/frames/house_frame_mask.dds":  "",
	"gfx/interface/coat_of_arms/title_mask.dds":               "",
	"gfx/interface/icons/realm_frames/other_default_mask.dds": "",
}

// writeFile writes a file below a folder and returns its path.
func writeFile(t *testing.T, folder, relativePath, text string) string {
	t.Helper()

	path := files.Join(folder, relativePath)
	if err := files.WriteContent(path, []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}

	return path
}

// makePNG returns the content of a clear picture of 8 by 4 pixels.
func makePNG(t *testing.T) string {
	t.Helper()

	var content bytes.Buffer
	if err := png.Encode(&content, image.NewNRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatalf("encode a picture: %v", err)
	}

	return content.String()
}
