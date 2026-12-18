package agent

import (
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
)

func TestService_ListAgentFiles(t *testing.T) {
	const loaded, asked, none = ReadingLoaded, ReadingAsked, ReadingNone
	service, modFolder := makeService(t, map[string]string{
		"CLAUDE.md": "", "AGENTS.md": "", ".claude/skills/feast/SKILL.md": "", ".agents/rules/a.md": "", "README.md": "",
	})
	otherFolder := addExternalMod(t, service)
	agentFolder := service.workspace.FindOpenWorkspace().AgentFolder
	writeFile(t, agentFolder, "AGENTS.md", "")
	writeFile(t, agentFolder, "CLAUDE.md", "")
	writeFile(t, agentFolder, ".agents/skills/plan/SKILL.md", "")

	type listedFile struct {
		Path, MovePath                      string
		Claude, Codex, Copilot, Antigravity FileReading
		IsMissing, HasWarning               bool
		Skills                              []string
	}
	home := filepath.Dir(service.folders.Config)
	want := []listedFile{
		{Path: files.Join(home, ".claude/CLAUDE.md"), Claude: loaded, IsMissing: true},
		{Path: files.Join(home, ".codex/AGENTS.md"), Codex: loaded, IsMissing: true},
		{Path: files.Join(home, ".copilot/copilot-instructions.md"), Copilot: loaded, IsMissing: true},
		{Path: files.Join(home, ".gemini/GEMINI.md"), Antigravity: asked, IsMissing: true},
		{
			Path: files.Join(agentFolder, ".agents/skills"), Skills: []string{"plan"},
			Claude: loaded, Codex: loaded, Copilot: loaded, Antigravity: loaded,
		},
		// Claude loads the first of the two that is there.
		{
			Path: files.Join(agentFolder, "AGENTS.md"), HasWarning: true,
			Claude: asked, Codex: loaded, Copilot: loaded, Antigravity: loaded,
		},
		{Path: files.Join(agentFolder, "CLAUDE.md"), Claude: loaded, Codex: asked, Copilot: loaded, Antigravity: asked},
		{
			Path: files.Join(modFolder, ".agents/rules/a.md"), MovePath: files.Join(agentFolder, ".agents/rules/a.md"),
			Claude: asked, Codex: asked, Copilot: asked, Antigravity: loaded,
		},
		{
			Path: files.Join(modFolder, ".claude/skills"), Skills: []string{"feast"},
			MovePath: files.Join(modFolder, ".agents/skills"), HasWarning: true,
			Claude: loaded, Codex: none, Copilot: none, Antigravity: loaded,
		},
		{
			Path: files.Join(modFolder, "AGENTS.md"), MovePath: files.Join(agentFolder, "AGENTS.md"),
			Claude: asked, Codex: asked, Copilot: asked, Antigravity: loaded,
		},
		{
			Path: files.Join(modFolder, "CLAUDE.md"), MovePath: files.Join(agentFolder, "CLAUDE.md"),
			Claude: loaded, Codex: asked, Copilot: asked, Antigravity: asked,
		},
		{Path: files.Join(otherFolder, "AGENTS.md"), Claude: none, Codex: none, Copilot: none, Antigravity: none},
	}

	var got []listedFile
	for _, file := range service.ListAgentFiles() {
		got = append(got, listedFile{
			Path: file.Place.Path, MovePath: file.MovePath, IsMissing: file.IsMissing, HasWarning: file.Warning != "",
			Skills: file.Skills, Claude: file.Readings["claude-acp"], Codex: file.Readings["codex-acp"],
			Copilot: file.Readings["github-copilot-cli"], Antigravity: file.Readings["antigravity-acp"],
		})
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListAgentFiles() mismatch (-want +got):\n%s", diff)
	}

	service.workspace.CloseWorkspace()
	if got := service.ListAgentFiles(); got != nil {
		t.Errorf("ListAgentFiles() with no workspace open = %+v, want none", got)
	}
}

func TestDescribeAskedFiles(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{"AGENTS.md": ""})
	listed := service.ListAgentFiles()

	want := "The user keeps instructions in the workspace's folders. Before you work in one of these folders, read " +
		"its instruction file below and follow it.\n- " + files.Join(modFolder, "AGENTS.md")
	if got := describeAskedFiles(listed, "claude-acp"); got != want {
		t.Errorf("describeAskedFiles(claude-acp) = %q, want %q", got, want)
	}
	if got := describeAskedFiles(listed, "antigravity-acp"); got != "" {
		t.Errorf("describeAskedFiles(antigravity-acp) = %q, want none, as it loads the one there is", got)
	}
}

func TestService_CreateAgentFile(t *testing.T) {
	service, modFolder := makeService(t, nil)
	agentFolder := service.workspace.FindOpenWorkspace().AgentFolder

	tests := []struct {
		options  AgentFileOptions
		wantPath string
		wantText string
		wantErr  bool
	}{
		{wantPath: files.Join(agentFolder, "AGENTS.md")},
		{options: AgentFileOptions{Folder: modFolder}, wantPath: files.Join(modFolder, "AGENTS.md")},
		{
			options:  AgentFileOptions{Folder: modFolder, Label: "skill", Name: "Write feasts"},
			wantPath: files.Join(modFolder, ".agents/skills/Write feasts/SKILL.md"),
			wantText: "---\nname: Write feasts\ndescription: \n---\n\n",
		},
		{
			options:  AgentFileOptions{Label: "command", Name: "feast"},
			wantPath: files.Join(agentFolder, ".claude/commands/feast.md"), wantText: "---\ndescription: \n---\n\n",
		},
		{options: AgentFileOptions{Folder: modFolder, Label: "command", Name: "feast"}, wantErr: true},
		{options: AgentFileOptions{Label: "skill", Name: "../feast"}, wantErr: true},
		{options: AgentFileOptions{Label: "skill"}, wantErr: true},
		{options: AgentFileOptions{Label: "other", Name: "feast"}, wantErr: true},
		{options: AgentFileOptions{Folder: filepath.Dir(modFolder)}, wantErr: true},
		{wantErr: true}, // the first has made it
	}

	for _, test := range tests {
		undo, err := service.CreateAgentFile(test.options)
		if (err != nil) != test.wantErr {
			t.Errorf("CreateAgentFile(%+v) = %v, want error presence = %t", test.options, err, test.wantErr)
		}
		if test.wantErr {
			continue
		}
		if got := readFile(t, test.wantPath); !files.IsFile(test.wantPath) || got != test.wantText || len(undo.Parts) == 0 {
			t.Errorf("CreateAgentFile(%+v) made %q in %s, want %q", test.options, got, test.wantPath, test.wantText)
		}
	}
}

func TestService_MoveAgentFile(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{"AGENTS.md": "feasts\n"})
	path := files.Join(modFolder, "AGENTS.md")
	moved := files.Join(service.workspace.FindOpenWorkspace().AgentFolder, "AGENTS.md")

	undo, err := service.MoveAgentFile(path)
	if err != nil || files.IsFile(path) || readFile(t, moved) != "feasts\n" {
		t.Fatalf("MoveAgentFile() = %v, want the file in the agent folder", err)
	}
	if _, err := service.MoveAgentFile(moved); err == nil {
		t.Error("MoveAgentFile() of a file that is best left returned no error")
	}

	if _, err := service.workspace.ApplyEdit(undo); err != nil || !files.IsFile(path) {
		t.Errorf("ApplyEdit() of the undo = %v, want the file back in the mod", err)
	}
}
