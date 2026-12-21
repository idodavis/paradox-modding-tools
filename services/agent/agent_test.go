package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	workspaceID = "workspace"

	// runID is that of the agent makeService has running.
	runID = "run"

	traitsPath = "common/traits/00_traits.txt"
)

func TestService_ServiceStartup(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{traitsPath: "brave = { }\n"})
	gone := files.Join(resolveReviews(service.folders), "gone/"+textIndex)
	writeFile(t, filepath.Dir(gone), textIndex, "")

	reviewsChanged := make(chan struct{}, 10)
	t.Cleanup(service.app.Event.On(EventReviewsChanged, func(*application.CustomEvent) { reviewsChanged <- struct{}{} }))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := service.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup() returned an error: %v", err)
	}

	turnID := beginTurn(t, service)
	writeFile(t, modFolder, traitsPath, "brave = { }\ncalm = { }\n")
	if _, err := service.NoteFiles(turnID, []string{files.Join(modFolder, traitsPath)}); err != nil {
		t.Fatalf("NoteFiles() returned an error: %v", err)
	}

	select {
	case <-reviewsChanged:
	case <-time.After(5 * time.Second):
		t.Error("EventReviewsChanged was not sent for a file that came under review")
	}

	cancel()
	if err := service.ServiceShutdown(); err != nil {
		t.Errorf("ServiceShutdown() returned an error: %v", err)
	}
	if !files.IsFile(gone) {
		t.Errorf("%s was deleted, though nothing has edited the config", gone)
	}
	if index := files.Join(resolveReviews(service.folders), workspaceID+"/"+textIndex); !files.IsFile(index) {
		t.Errorf("after ServiceShutdown() the reviews are not in %s", index)
	}
}

func TestService_ListAgents(t *testing.T) {
	service, _ := makeService(t, nil)
	writeFile(t, filepath.Join(service.resolveInstalls("codex-acp"), "a"), installFile,
		`{"version": "1.2.3", "program": "codex.js", "usesUserProgram": true, "installedAt": "2026-12-17T10:00:00Z"}`)
	service.setLastError("claude-acp", os.ErrPermission)

	var ids []string
	for _, listed := range service.ListAgents() {
		ids = append(ids, listed.ID)

		isInstalled := listed.InstalledVersion == "1.2.3" && listed.UsesUserProgram
		if isInstalled != (listed.ID == "codex-acp") {
			t.Errorf("ListAgents() has %s installed as %q", listed.ID, listed.InstalledVersion)
		}
		if hasError := listed.LastError != ""; hasError != (listed.ID == "claude-acp") {
			t.Errorf("ListAgents() has the last error %q for %s", listed.LastError, listed.ID)
		}
	}

	want := []string{"claude-acp", "codex-acp", "github-copilot-cli", "copilot-language-server", "antigravity-acp"}
	if !slices.Equal(ids, want) {
		t.Errorf("ListAgents() = %q, want %q", ids, want)
	}
}

// makeService returns a service with a small Crusader Kings III and a mod of the given files open,
// and Claude running, and the mod's folder.
func makeService(t *testing.T, mod map[string]string) (service *Service, modFolder string) {
	t.Helper()

	home := t.TempDir()
	for _, variable := range []string{"HOME", "USERPROFILE", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(variable, home)
	}
	for _, variable := range []string{"TMP", "TMPDIR"} {
		t.Setenv(variable, filepath.Join(home, "tmp"))
	}
	t.Setenv("PATH", "")

	installFolder, userDataFolder := filepath.Join(home, "Crusader Kings III"), filepath.Join(home, "user data")
	writeFile(t, installFolder, "launcher/launcher-settings.json",
		fmt.Sprintf(`{"rawVersion": "1.0.0", "gameDataPath": %q}`, filepath.ToSlash(userDataFolder)))
	writeFile(t, installFolder, "binaries/ck3.exe", "")
	writeFile(t, installFolder, "game/common/traits/_traits.info", "")
	writeFile(t, installFolder, "game/"+traitsPath, "lustful = { }\n")
	// Dumps newer than the game's program are current, and far smaller than the ones PMT ships.
	writeFile(t, userDataFolder, "logs/effects.log", "Effect Documentation:\n\n--------------------\n\nadd_gold - Adds gold\n")
	modFolder = filepath.Join(home, "mods", "feasts")
	writeFile(t, modFolder, "descriptor.mod", "name=\"Feasts\"\nsupported_version=\"1.0.*\"\n")
	for relativePath, text := range mod {
		writeFile(t, modFolder, relativePath, text)
	}

	folders := app.Folders{
		Config: filepath.Join(home, "pmt"), Cache: filepath.Join(home, "pmt", "cache"),
		Patches: filepath.Join(home, "pmt", "patches"), Trash: filepath.Join(home, "pmt", "trash"),
	}
	testApp := application.New(application.Options{})
	config := app.OpenConfig(testApp, filepath.Join(folders.Config, "config.json"))
	err := config.Edit("", func(config *app.Config) error {
		config.Installs = []app.Install{{ID: "install", Game: install.CK3, Name: "CK3", Folder: installFolder}}
		config.Workspaces = []app.Workspace{{
			ID: workspaceID, Name: "Feasts", InstallID: "install", Mods: []app.Mod{{ID: "feasts", Folder: modFolder}},
		}}

		return nil
	})
	if err != nil {
		t.Fatalf("write the config: %v", err)
	}

	jobs := app.NewRunningJobs(testApp)
	layout := app.NewService(testApp, config, jobs, folders, nil, app.DevVersion, "")
	workspaces := workspace.NewService(testApp, config, jobs, folders, layout, ListHomePaths())
	t.Cleanup(func() {
		if err := workspaces.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
	})
	if err := workspaces.OpenWorkspace(workspaceID); err != nil {
		t.Fatalf("OpenWorkspace() returned an error: %v", err)
	}

	client := fetch.New(filepath.Join(folders.Cache, "fetched"))
	service = NewService(testApp, config, jobs, folders, client, workspaces)
	agentFolder, err := workspaces.CreateAgentFolder()
	if err != nil {
		t.Fatalf("CreateAgentFolder() returned an error: %v", err)
	}
	service.running = []*runningAgent{{
		id: runID, agent: &offeredAgents[0], planFolders: []string{filepath.Join(agentFolder, "plans")},
	}}

	return service, modFolder
}

// addExternalMod adds an external mod with an AGENTS.md to the open workspace, after the one
// makeService made, and returns its folder.
func addExternalMod(t *testing.T, service *Service) string {
	t.Helper()

	folder := filepath.Join(filepath.Dir(service.folders.Config), "mods", "other")
	writeFile(t, folder, "descriptor.mod", "name=\"Other\"\nsupported_version=\"1.0.*\"\n")
	writeFile(t, folder, "AGENTS.md", "")
	if err := service.workspace.AddMods(workspaceID, []workspace.AddedMod{{Folder: folder, IsExternal: true}}); err != nil {
		t.Fatalf("AddMods() returned an error: %v", err)
	}

	return folder
}

// beginTurn begins a turn of the agent makeService has running, and returns its id.
func beginTurn(t *testing.T, service *Service) string {
	t.Helper()

	turnID, err := service.BeginTurn(runID)
	if err != nil {
		t.Fatalf("BeginTurn() returned an error: %v", err)
	}

	return turnID
}

// writeFile writes a file by its relative path from a folder, as another program does, and returns
// its path.
func writeFile(t *testing.T, folder, relativePath, text string) string {
	t.Helper()

	path := files.Join(folder, relativePath)
	if err := files.WriteContent(path, []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}

	return path
}

// readFile returns the text of a file, and "" for one that is gone.
func readFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(content)
}
