package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
)

func TestService_OpenWorkspace(t *testing.T) {
	service := makeService(t,
		map[string]string{traitsPath: "brave = { }\n"},
		map[string]string{"common/traits/a.txt": "calm = { }\n"},
		map[string]string{"common/traits/b.txt": "brave = { }\ncold = { }\n"},
	)
	changed := followEvent(t, service, EventOpenWorkspaceChanged)

	open := openWorkspace(t, service)
	waitFor(t, changed)
	if want := []string{"brave", "calm", "cold"}; !slices.Equal(listTraits(open), want) {
		t.Errorf("the open workspace has the traits %q, want %q", listTraits(open), want)
	}
	if definition, _ := open.LoadOrder.Lookup("traits", "brave", ""); definition.Copies[0].Origin != lastMod {
		t.Errorf("the winner of brave is of %q, want %q", definition.Copies[0].Origin, lastMod)
	}
	if open.Install.Version.String() != "1.0.0" || open.Install.ScannedAt.IsZero() {
		t.Errorf("the install is %+v, want version 1.0.0 and the time it was scanned", open.Install)
	}

	if openWorkspace(t, service) != open {
		t.Error("OpenWorkspace() of the open workspace opened it again")
	}
}

func TestService_OpenWorkspaceMissingInstall(t *testing.T) {
	service := makeService(t, nil)
	if err := os.RemoveAll(service.config.Config().Installs[0].Folder); err != nil {
		t.Fatalf("delete the game: %v", err)
	}

	if err := service.OpenWorkspace(workspaceID); err == nil {
		t.Error("OpenWorkspace() with the game gone returned no error, want one")
	}
	if workspace := service.ListWorkspaces()[0]; workspace.OpenError == "" || service.FindOpenWorkspace() != nil {
		t.Errorf("after an error ListWorkspaces() gives %+v, want its OpenError and no open workspace", workspace)
	}
}

func TestService_OpenWorkspaceNoDumps(t *testing.T) {
	service := makeService(t, nil)
	open := openWorkspace(t, service)
	if open.Dumps.DumpsState != schema.DumpsOwn || open.DefinitionCounts[schema.Effects] == 0 {
		t.Errorf("the dumps read are %q with %v, want the game's own and its effect",
			open.Dumps.DumpsState, open.DefinitionCounts)
	}
	service.CloseWorkspace()

	home := filepath.Dir(service.config.Config().Installs[0].Folder)
	if err := os.Remove(filepath.Join(home, "user data", effectsPath)); err != nil {
		t.Fatalf("delete the dump: %v", err)
	}

	open = openWorkspace(t, service)
	if open.Dumps.DumpsState != schema.DumpsSnapshot || open.DefinitionCounts[schema.Effects] < 100 {
		t.Errorf("with no dumps of the game's the ones read are %q with %v, want the ones PMT ships",
			open.Dumps.DumpsState, open.DefinitionCounts)
	}
}

func TestService_OpenWorkspaceUpdatedGame(t *testing.T) {
	service := makeService(t, nil)
	openWorkspace(t, service)
	service.CloseWorkspace()

	launcherPath := files.Join(service.config.Config().Installs[0].Folder, "launcher/launcher-settings.json")
	launcher := strings.Replace(readFile(t, launcherPath), "1.0.0", "1.1.0", 1)
	writeFile(t, "", launcherPath, launcher)

	open := openWorkspace(t, service)
	if got := open.UpdatedFrom.String(); got != "1.0.0" || open.Install.Version.String() != "1.1.0" {
		t.Errorf("the game is updated from %q to %q, want from 1.0.0 to 1.1.0", got, open.Install.Version)
	}
}

func TestService_OpenWorkspaceFollowsDisk(t *testing.T) {
	service := makeService(t, nil, nil)
	folder := openWorkspace(t, service).Mods[0].Folder

	tests := []struct {
		name         string
		relativePath string
		text         string
		wantTraits   []string
		wantName     string
	}{
		{
			name: "file_in_a_new_folder", relativePath: traitsPath, text: "cold = { }\n",
			wantTraits: []string{"cold"}, wantName: "The first mod",
		},
		{
			name: "file_changed", relativePath: traitsPath, text: "warm = { }\n",
			wantTraits: []string{"warm"}, wantName: "The first mod",
		},
		{
			name: "descriptor", relativePath: "descriptor.mod", text: "name=\"Renamed\"\n",
			wantTraits: []string{"warm"}, wantName: "Renamed",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := followEvent(t, service, EventFilesChanged)
			writeFile(t, folder, test.relativePath, test.text)

			waitFor(t, changed)
			open := service.FindOpenWorkspace()
			if got := listTraits(open); !slices.Equal(got, test.wantTraits) || open.Mods[0].Name != test.wantName {
				t.Errorf("after %s changed the mod %q has %q, want %q with %q",
					test.relativePath, open.Mods[0].Name, got, test.wantName, test.wantTraits)
			}
		})
	}
}

func TestService_CloseWorkspace(t *testing.T) {
	service := makeService(t, nil, nil)
	openWorkspace(t, service)

	service.CloseWorkspace()
	if open := service.FindOpenWorkspace(); open != nil {
		t.Errorf("after CloseWorkspace() %s is open", open.Name)
	}
	if _, err := service.FindPlace("x"); err == nil {
		t.Error("FindPlace() with no workspace open returned no error, want one")
	}
}

func TestService_OpenWorkspaceMissingMod(t *testing.T) {
	service := makeService(t, nil, nil, map[string]string{traitsPath: "calm = { }\n"})
	if err := os.RemoveAll(service.ListWorkspaces()[0].Mods[0].Folder); err != nil {
		t.Fatalf("delete the first mod: %v", err)
	}

	open := openWorkspace(t, service)
	if !open.Mods[0].IsMissing || open.Mods[1].IsMissing || !slices.Equal(listTraits(open), []string{"calm"}) {
		t.Errorf("the mods are %+v with the traits %q, want the first missing and calm", open.Mods, listTraits(open))
	}
}

func TestService_OpenWorkspaceOtherLanguage(t *testing.T) {
	service := makeService(t, map[string]string{
		"localization/english/a_l_english.yml": "l_english:\n calm: \"Calm\"\n",
		"localization/french/a_l_french.yml":   "l_french:\n calm: \"Calme\"\n",
	})
	open := openWorkspace(t, service)
	if got := open.LoadOrder.Languages; len(got) != 1 {
		t.Fatalf("the workspace is read in %q, want English alone", got)
	}

	err := service.editWorkspace(open.ID, func(_ *app.Config, workspace *app.Workspace) error {
		workspace.Settings = map[app.SettingKey]any{app.LanguageSetting: "l_french"}

		return nil
	})
	if err != nil {
		t.Fatalf("give the workspace another language: %v", err)
	}
	if err := service.refreshOpen(open.ID); err != nil {
		t.Fatalf("refreshOpen() returned an error: %v", err)
	}
	if got := service.FindOpenWorkspace().LoadOrder.Languages; len(got) != 2 || got[0] != "l_french" {
		t.Errorf("after the workspace got another language it is read in %q, want French, then English", got)
	}
}

// listTraits returns the keys of the traits of the open workspace, sorted.
func listTraits(open *OpenWorkspace) []string {
	var keys []string
	for _, definition := range open.LoadOrder.List("traits", "") {
		keys = append(keys, definition.Key)
	}
	slices.Sort(keys)

	return keys
}

// findModFile returns the path of a file of a mod of the open workspace.
func findModFile(open *OpenWorkspace, position int, relativePath string) string {
	return files.Join(filepath.Clean(open.Mods[position].Folder), relativePath)
}
