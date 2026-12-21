package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
)

func TestService_describeProgram(t *testing.T) {
	service, _ := makeService(t, nil)
	claude, antigravity := &offeredAgents[0], &offeredAgents[4]
	for _, agent := range []*OfferedAgent{claude, antigravity} {
		if got, _, err := service.describeProgram(agent); err == nil {
			t.Errorf("describeProgram(%s) with nothing installed = %+v, want an error", agent.ID, got)
		}
	}

	own := writeInstall(t, service, antigravity.ID, "agy", false)
	if got, _, err := service.describeProgram(antigravity); err != nil || got.Path != own || len(got.Args) != 0 {
		t.Errorf("describeProgram(%s) = %+v, %v, want %s alone", antigravity.ID, got, err, own)
	}

	// Claude's adapter runs on Node, and on the Claude Code the user has.
	script := writeInstall(t, service, claude.ID, "claude.js", true)
	nodePath := writeInstall(t, service, nodeID, describeSystem().nodePath, false)
	if got, _, err := service.describeProgram(claude); err == nil {
		t.Errorf("describeProgram(%s) with the user's own program gone = %+v, want an error", claude.ID, got)
	}

	name := "claude"
	if filepath.Ext(nodePath) != "" {
		name += filepath.Ext(nodePath)
	}
	home := filepath.Dir(service.folders.Config)
	userPath := writeFile(t, home, ".local/bin/"+name, "")
	got, _, err := service.describeProgram(claude)
	if err != nil {
		t.Fatalf("describeProgram(%s) returned an error: %v", claude.ID, err)
	}
	if got.Path != nodePath || !slices.Equal(got.Args, []string{script}) {
		t.Errorf("describeProgram(%s) runs %s with %q, want %s with %s", claude.ID, got.Path, got.Args, nodePath, script)
	}
	if want := "CLAUDE_CODE_EXECUTABLE=" + userPath; !slices.Contains(got.Variables, want) {
		t.Errorf("describeProgram(%s) has the variables %q, want %q among them", claude.ID, got.Variables, want)
	}
}

func TestService_resolveFolders(t *testing.T) {
	service, modFolder := makeService(t, nil)
	otherFolder := addExternalMod(t, service)
	agentFolder := service.workspace.FindOpenWorkspace().AgentFolder
	claude, completion := &offeredAgents[0], &offeredAgents[3]

	tests := []struct {
		agent      *OfferedAgent
		activeFile string
		want       StartedAgent
	}{
		{agent: claude, want: StartedAgent{Folder: agentFolder, OtherFolders: []string{modFolder}}},
		{
			agent: completion, activeFile: files.Join(otherFolder, "a.txt"),
			want: StartedAgent{Folder: otherFolder, OtherFolders: []string{modFolder}},
		},
		{agent: completion, want: StartedAgent{Folder: modFolder, OtherFolders: []string{otherFolder}}},
	}

	for _, test := range tests {
		got, err := service.resolveFolders(test.agent, test.activeFile)
		if err != nil {
			t.Fatalf("resolveFolders(%s, %q) returned an error: %v", test.agent.ID, test.activeFile, err)
		}
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("resolveFolders(%s, %q) mismatch (-want +got):\n%s", test.agent.ID, test.activeFile, diff)
		}
	}

	service.workspace.CloseWorkspace()
	got, err := service.resolveFolders(claude, "")
	if err != nil || !files.IsFolder(got.Folder) || len(got.OtherFolders) != 0 {
		t.Errorf("resolveFolders() with no workspace open = %+v, %v, want an empty folder of PMT's own", got, err)
	}
}

func TestService_resolvePlaceholders(t *testing.T) {
	service, modFolder := makeService(t, nil)
	err := service.config.Edit(app.SectionSettings, func(config *app.Config) error {
		config.Settings = map[app.SettingKey]any{
			app.ShellAllowedSetting: []string{"git status"}, app.ShellDeniedSetting: []string{"rm", "a.exe"},
		}

		return nil
	})
	if err != nil {
		t.Fatalf("write the settings: %v", err)
	}

	claude := &offeredAgents[0]
	values := service.resolvePlaceholders(claude, StartedAgent{Folder: "agents", OtherFolders: []string{modFolder}})
	gameFolder := service.workspace.FindOpenWorkspace().Install.Folder

	want := map[string][]string{
		"mods": {modFolder}, "folders": {"agents", modFolder}, "read_only": {toRulePath(claude, gameFolder)},
		"allowed": {"git status"}, "allowed_regexp": {"git status"},
		"denied": {"rm", "a.exe"}, "denied_regexp": {"rm", `a\.exe`},
	}
	if diff := cmp.Diff(want, values.lists); diff != "" {
		t.Errorf("resolvePlaceholders() mismatch (-want +got):\n%s", diff)
	}
}

func TestService_listHelpArguments(t *testing.T) {
	service, _ := makeService(t, nil)
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find the test's own program: %v", err)
	}

	// A test's program writes its help as an error, as Antigravity does.
	agent := &OfferedAgent{helpArguments: []string{"-test.run={agent_folder}", "-gone={agent_folder}"}}
	values := placeholderValues{texts: map[string]string{"agent_folder": "agents"}}
	got := service.listHelpArguments(agent, program.Program{Path: executable}, values)
	if want := []string{"-test.run=agents"}; !slices.Equal(got, want) {
		t.Errorf("listHelpArguments() = %q, want %q", got, want)
	}
}

func TestWriteAgentFiles(t *testing.T) {
	const settingsPath = ".antigravity/.gemini/antigravity-cli/settings.json"
	folder := t.TempDir()
	skills := filepath.Join(folder, ".claude", "skills")
	writeFile(t, skills, "a/SKILL.md", "")
	writeFile(t, folder, settingsPath, `{"theme": "dark", "permissions": {"allow": ["command(old)"]}}`)
	antigravity := &offeredAgents[4]
	values := placeholderValues{lists: map[string][]string{
		"folders": {folder}, "read_only": {"C:/ck3", "C:/other"}, "allowed_regexp": {"git status"}, "denied_regexp": nil,
	}}

	if err := writeAgentFiles(antigravity, folder, values); err != nil {
		t.Fatalf("writeAgentFiles() returned an error: %v", err)
	}

	wants := map[string]any{
		settingsPath: map[string]any{"theme": "dark", "permissions": map[string]any{
			"allow": []any{"command(regex:git status)"}, "deny": []any{"write_file(C:/ck3)", "write_file(C:/other)"},
		}},
		".antigravity/.gemini/config/skills.json": map[string]any{"entries": []any{
			map[string]any{"path": skills}, map[string]any{"path": "~/.agents/skills"},
		}},
	}
	for relativePath, want := range wants {
		var got any
		if err := json.Unmarshal([]byte(readFile(t, files.Join(folder, relativePath))), &got); err != nil {
			t.Fatalf("decode %s: %v", relativePath, err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("writeAgentFiles() wrote another %s (-want +got):\n%s", relativePath, diff)
		}
	}

	writeFile(t, folder, settingsPath, "not JSON")
	if err := writeAgentFiles(antigravity, folder, values); err == nil || readFile(t, files.Join(folder, settingsPath)) != "not JSON" {
		t.Errorf("writeAgentFiles() over a file that is not JSON = %v, want an error and the file kept", err)
	}
}

func TestService_DeleteSession(t *testing.T) {
	service, _ := makeService(t, nil)
	writeInstall(t, service, "antigravity-acp", "agy", false)
	plans := filepath.Join(service.workspace.FindOpenWorkspace().AgentFolder, ".antigravity")
	writeFile(t, plans, "plan.md", "")

	tests := []struct{ agentID, sessionID string }{
		{agentID: "gone", sessionID: "a"},
		{agentID: "claude-acp", sessionID: "a"},
		{agentID: "antigravity-acp", sessionID: ".."},
		{agentID: "antigravity-acp", sessionID: ""},
		{agentID: "antigravity-acp", sessionID: "a"}, // what was installed is no program
	}

	for _, test := range tests {
		if err := service.DeleteSession(test.agentID, test.sessionID); err == nil {
			t.Errorf("DeleteSession(%q, %q) returned no error", test.agentID, test.sessionID)
		}
	}
	if !files.IsFolder(plans) {
		t.Error("DeleteSession() that fails deleted plans, want them kept")
	}
}

// writeInstall writes what an install of an id leaves, and returns the path of its program.
func writeInstall(t *testing.T, service *Service, id, programName string, usesUserProgram bool) string {
	t.Helper()

	folder := filepath.Join(service.resolveInstalls(id), "a")
	writeFile(t, folder, installFile, fmt.Sprintf(
		`{"version": "1.0.0", "program": %q, "usesUserProgram": %t, "installedAt": "2026-12-17T10:00:00Z"}`,
		programName, usesUserProgram))

	return writeFile(t, folder, programName, "")
}
