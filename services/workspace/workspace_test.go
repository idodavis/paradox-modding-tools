package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
)

// The ids of what makeService makes.
const (
	installID   = "install"
	workspaceID = "workspace"
	firstMod    = "first"
	lastMod     = "last"
)

// The paths of the file that most tests write, and of the dump of makeService's game, which is
// below its user data folder.
const (
	traitsPath  = "common/traits/00_traits.txt"
	effectsPath = "logs/effects.log"
)

func TestService_CreateWorkspace(t *testing.T) {
	service := makeService(t, nil)
	home := filepath.Dir(service.config.Config().Installs[0].Folder)
	newMod := AddedMod{New: &install.NewModOptions{Name: "Feast", ParentFolder: filepath.Join(home, "mods")}}
	asked := app.Workspace{InstallID: installID}
	described, err := service.DescribeNewWorkspace(asked, []AddedMod{newMod}, nil)
	if err != nil || described.Name != "Feast" || !files.IsUnder(home, described.NewMods[0].Folder) {
		t.Fatalf("DescribeNewWorkspace() = %+v, %v, want one named Feast with a folder of the test's own", described, err)
	}

	tests := []struct {
		name      string
		workspace app.Workspace
		added     []AddedMod
		wantMods  int
		wantErr   bool
	}{
		{name: "no_name", workspace: app.Workspace{InstallID: installID}, wantErr: true},
		{name: "no_install", workspace: app.Workspace{Name: "Feasts"}, wantErr: true},
		{
			name: "second_mod_is_missing", workspace: app.Workspace{Name: "Feasts", InstallID: installID},
			added: []AddedMod{newMod, {Folder: filepath.Join(t.TempDir(), "gone")}}, wantErr: true,
		},
		{
			name: "new_mod", workspace: app.Workspace{Name: "Feasts", InstallID: installID},
			added: []AddedMod{newMod}, wantMods: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			id, err := service.CreateWorkspace(test.workspace, test.added)
			if gotErr := err != nil; gotErr != test.wantErr {
				t.Fatalf("CreateWorkspace() error = %v, want error presence = %t", err, test.wantErr)
			}

			if test.wantErr {
				if count := len(service.ListWorkspaces()); count != 1 {
					t.Errorf("after an error PMT has %d workspaces, want the 1 before", count)
				}
				described, err := service.DescribeNewWorkspace(asked, []AddedMod{newMod}, nil)
				if err != nil || described.Refusal != "" {
					t.Errorf("after an error the new mod's folder is still there: DescribeNewWorkspace() = %+v, %v", described, err)
				}

				return
			}

			workspace, err := service.config.Config().LookupWorkspace(id)
			if err != nil || len(workspace.Mods) != test.wantMods {
				t.Fatalf("the workspace made is %+v, %v, want one with %d mods", workspace, err, test.wantMods)
			}
			if mod := workspace.Mods[0]; mod.Color != "o1" || !files.IsFile(filepath.Join(mod.Folder, "descriptor.mod")) {
				t.Errorf("the new mod is %+v, want one with the first color and a descriptor", mod)
			}
		})
	}
}

func TestService_SaveWorkspace(t *testing.T) {
	service := makeService(t, nil, nil)
	before := service.ListWorkspaces()[0]

	tests := []struct {
		name            string
		agentFolder     string
		wantAgentFolder string
		wantErr         bool
	}{
		{name: "folder_pmt_would_make", agentFolder: before.AgentFolder},
		{name: "folder_of_a_mod", agentFolder: before.Mods[0].Folder, wantErr: true},
		{name: "folder_in_a_mod", agentFolder: filepath.Join(before.Mods[0].Folder, "notes"), wantErr: true},
		{name: "folder_in_temp", agentFolder: filepath.Join(os.TempDir(), "notes"), wantErr: true},
		{name: "folder_picked", agentFolder: before.Mods[0].Folder + "_notes", wantAgentFolder: before.Mods[0].Folder + "_notes"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			saved := before.Workspace
			saved.AgentFolder, saved.Mods = test.agentFolder, nil
			if err := service.SaveWorkspace(saved); (err != nil) != test.wantErr {
				t.Fatalf("SaveWorkspace() error = %v, want error presence = %t", err, test.wantErr)
			}

			got, err := service.config.Config().LookupWorkspace(workspaceID)
			if err != nil || got.AgentFolder != test.wantAgentFolder || len(got.Mods) != 1 {
				t.Errorf("SaveWorkspace() left %+v, %v, want the agent folder %q and the 1 mod", got, err, test.wantAgentFolder)
			}
		})
	}
}

func TestService_DeleteWorkspace(t *testing.T) {
	service := makeService(t, nil, nil)
	openWorkspace(t, service)
	modFolder := service.FindOpenWorkspace().Mods[0].Folder
	agentFolder, err := service.CreateAgentFolder()
	if err != nil {
		t.Fatalf("CreateAgentFolder() returned an error: %v", err)
	}
	writeFile(t, agentFolder, "plans/feast.md", "# Feast\n")

	if err := service.DeleteWorkspace(workspaceID, DeleteOptions{WithAgentFolder: true}); err != nil {
		t.Fatalf("DeleteWorkspace() returned an error: %v", err)
	}
	if open := service.FindOpenWorkspace(); open != nil {
		t.Errorf("the deleted workspace %s is still open", open.Name)
	}
	if count := len(service.ListWorkspaces()); count != 0 {
		t.Errorf("after DeleteWorkspace() PMT has %d workspaces, want 0", count)
	}
	if files.IsFolder(filepath.Dir(agentFolder)) || !files.IsFolder(modFolder) {
		t.Errorf("after DeleteWorkspace() the agent folder %s is there or the mod %s is gone", agentFolder, modFolder)
	}

	trashed, err := filepath.Glob(filepath.Join(service.folders.Trash, "*", agentNotes, "plans", "feast.md"))
	if err != nil || len(trashed) != 1 {
		t.Errorf("the trash has %q, %v, want the agent folder's file", trashed, err)
	}
}

func TestService_DeleteWorkspaceSharedFolder(t *testing.T) {
	service := makeService(t, nil, nil)
	modFolder := service.ListWorkspaces()[0].Mods[0].Folder
	err := service.config.Edit(app.SectionWorkspaces, func(config *app.Config) error {
		config.Workspaces[0].AgentFolder = filepath.Dir(modFolder)

		return nil
	})
	if err != nil {
		t.Fatalf("make the mods' folder the agent folder: %v", err)
	}

	if err := service.DeleteWorkspace(workspaceID, DeleteOptions{WithAgentFolder: true}); err == nil {
		t.Error("DeleteWorkspace() of an agent folder that holds a mod returned no error, want one")
	}
	if !files.IsFolder(modFolder) || len(service.ListWorkspaces()) != 1 {
		t.Errorf("after an error the mod %s or the workspace is gone", modFolder)
	}
}

func TestService_Reset(t *testing.T) {
	service := makeService(t, nil, nil)
	openWorkspace(t, service)
	modFolder := service.FindOpenWorkspace().Mods[0].Folder

	if err := service.Reset(); err != nil {
		t.Fatalf("Reset() returned an error: %v", err)
	}
	if config := service.config.Config(); len(config.Installs) != 0 || len(config.Workspaces) != 0 {
		t.Errorf("Reset() left the config %+v, want an empty one", config)
	}
	for _, folder := range []string{service.folders.Cache, service.folders.Patches} {
		if files.IsFolder(folder) {
			t.Errorf("Reset() left %s", folder)
		}
	}
	if service.FindOpenWorkspace() != nil || !files.IsFolder(modFolder) {
		t.Errorf("after Reset() a workspace is open or the mod %s is gone", modFolder)
	}
}

func TestService_CreateAgentFolder(t *testing.T) {
	service := makeService(t, nil, nil)
	openWorkspace(t, service)

	folder, err := service.CreateAgentFolder()
	if err != nil || !files.IsFolder(folder) {
		t.Fatalf("CreateAgentFolder() = %q, %v, want a folder on disk", folder, err)
	}

	renamed := service.FindOpenWorkspace().Workspace.Workspace
	renamed.Name = "Another name"
	if err := service.SaveWorkspace(renamed); err != nil {
		t.Fatalf("SaveWorkspace() returned an error: %v", err)
	}
	if got := service.FindOpenWorkspace().AgentFolder; got != folder {
		t.Errorf("after the workspace got another name its agent folder is %q, want %q", got, folder)
	}
}

func TestResolveAgentFolder(t *testing.T) {
	setHome(t)
	first := app.Workspace{ID: "a", Name: "My Mods"}
	first.AgentFolder = resolveAgentFolder(first, nil)
	picked := app.Workspace{ID: "c", Name: "My Mods", AgentFolder: "D:/notes"}

	tests := []struct {
		workspace app.Workspace
		want      string
	}{
		{workspace: app.Workspace{ID: "b", Name: "My Mods"}, want: "my_mods (2)/agent_notes"},
		{workspace: app.Workspace{ID: "b", Name: "Feasts"}, want: "feasts/agent_notes"},
		{workspace: app.Workspace{ID: "b", Name: "宴会"}, want: "b/agent_notes"},
	}

	for _, test := range tests {
		got := resolveAgentFolder(test.workspace, []app.Workspace{first, picked, test.workspace})
		base := filepath.Dir(filepath.Dir(first.AgentFolder))
		if want := files.Join(base, test.want); got != want {
			t.Errorf("resolveAgentFolder(%q) = %q, want %q", test.workspace.Name, got, want)
		}
	}

	if got := resolveAgentFolder(picked, nil); got != picked.AgentFolder {
		t.Errorf("resolveAgentFolder() = %q, want the folder picked, %q", got, picked.AgentFolder)
	}
}

// makeService returns a service with one workspace, which is not open: a small Crusader Kings III
// with the given files below its game folder, and a mod of each of the given files.
func makeService(t *testing.T, vanilla map[string]string, mods ...map[string]string) *Service {
	t.Helper()

	home := setHome(t)
	gameFolder := filepath.Join(home, "Crusader Kings III")

	// On disk before anything asks for it: a launcher's folder that is missing is passed over for
	// the one in the user's real Documents, where a new mod would then be made.
	userDataFolder := filepath.Join(home, "user data")
	writeFile(t, gameFolder, "launcher/launcher-settings.json",
		fmt.Sprintf(`{"rawVersion": "1.0.0", "gameDataPath": %q}`, filepath.ToSlash(userDataFolder)))
	writeFile(t, gameFolder, "binaries/ck3.exe", "")
	// Dumps newer than the game's program are current, and far smaller than the ones PMT ships.
	writeFile(t, userDataFolder, effectsPath, "Effect Documentation:\n\n--------------------\n\nadd_gold - Adds gold\n")
	writeFile(t, gameFolder, "game/common/traits/_traits.info", "")
	for relativePath, text := range vanilla {
		writeFile(t, gameFolder, "game/"+relativePath, text)
	}

	workspace := app.Workspace{ID: workspaceID, Name: "My Mods", InstallID: installID}
	for position, written := range mods {
		id := []string{firstMod, lastMod}[position]
		folder := filepath.Join(home, "mods", id)
		writeFile(t, folder, "descriptor.mod", fmt.Sprintf("name=%q\nsupported_version=\"1.0.*\"\n", "The "+id+" mod"))
		for relativePath, text := range written {
			writeFile(t, folder, relativePath, text)
		}

		workspace.Mods = append(workspace.Mods, app.Mod{ID: id, Folder: folder, Color: fmt.Sprintf("o%d", position+1)})
	}

	testApp := application.New(application.Options{})
	config := app.OpenConfig(testApp, filepath.Join(home, "pmt", "config.json"))
	err := config.Edit("", func(config *app.Config) error {
		config.Installs = []app.Install{{ID: installID, Game: install.CK3, Name: "Crusader Kings III", Folder: gameFolder}}
		config.Workspaces = []app.Workspace{workspace}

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
	service := NewService(testApp, config, jobs, folders, layout, []string{filepath.Join(home, ".claude", "skills")})
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
	})

	return service
}

// openWorkspace opens the workspace makeService made, and returns it.
func openWorkspace(t *testing.T, service *Service) *OpenWorkspace {
	t.Helper()

	if err := service.OpenWorkspace(workspaceID); err != nil {
		t.Fatalf("OpenWorkspace() returned an error: %v", err)
	}

	return service.FindOpenWorkspace()
}

// setHome points every folder of the user's and of a store's at a new folder, so that a test finds
// nothing of this computer's, and returns that folder. The system's Temp folder is another, since
// no agent folder may be in it.
func setHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	for _, variable := range []string{"HOME", "USERPROFILE", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(variable, home)
	}
	t.Setenv("XDG_DATA_HOME", "")

	for _, variable := range []string{"TMP", "TMPDIR"} {
		t.Setenv(variable, filepath.Join(home, "tmp"))
	}

	return home
}

// followEvent returns the data of each event of a name, as it is sent.
func followEvent(t *testing.T, service *Service, name string) <-chan any {
	t.Helper()

	sent := make(chan any, 100)
	t.Cleanup(service.app.Event.On(name, func(event *application.CustomEvent) { sent <- event.Data }))

	return sent
}

// waitFor returns the data of the next event, which a change on disk may take a moment to send.
func waitFor(t *testing.T, sent <-chan any) any {
	t.Helper()

	select {
	case data := <-sent:
		return data
	case <-time.After(10 * time.Second):
		t.Fatal("no event was sent in 10 seconds")

		return nil
	}
}

// writeFile writes a file below a folder and returns its path. A localization file gets its byte
// order mark.
func writeFile(t *testing.T, folder, relativePath, text string) string {
	t.Helper()

	if files.Classify(relativePath) == files.FormatLocalization {
		text = "\xEF\xBB\xBF" + text
	}

	path := files.Join(folder, relativePath)
	if err := files.WriteContent(path, []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}

	return path
}

// readFile returns the content of a file, and "" for one that is gone.
func readFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(content)
}
