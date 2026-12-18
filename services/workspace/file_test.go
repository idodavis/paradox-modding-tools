package workspace

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/app"
)

func TestService_FindPlace(t *testing.T) {
	service := makeService(t,
		map[string]string{traitsPath: "brave = { }\n"},
		map[string]string{traitsPath: "calm = { }\n", "notes.md": ""},
		map[string]string{traitsPath: "cold = { }\n"},
	)
	mods := slices.Clone(service.config.Config().Workspaces[0].Mods)
	mods[1].IsExternal = true
	if err := service.SaveMods(workspaceID, mods); err != nil {
		t.Fatalf("SaveMods() returned an error: %v", err)
	}

	open := openWorkspace(t, service)
	vanilla := files.Join(open.Install.Folder, "game/"+traitsPath)
	first, last := findModFile(open, 0, traitsPath), findModFile(open, 1, traitsPath)

	tests := []struct {
		name         string
		path         string
		wantOrigin   string
		wantDatabase string
		wantFormat   files.Format
		wantHiding   files.HidingRule
		wantCopies   []string
		wantReadOnly bool
	}{
		{
			name: "vanilla", path: vanilla, wantOrigin: files.OriginVanilla, wantDatabase: "traits",
			wantFormat: files.FormatScript, wantHiding: files.HidingShadowed, wantCopies: []string{first, last}, wantReadOnly: true,
		},
		{
			name: "own_mod", path: first, wantOrigin: firstMod, wantDatabase: "traits",
			wantFormat: files.FormatScript, wantHiding: files.HidingShadowed, wantCopies: []string{vanilla, last},
		},
		{
			name: "external_mod", path: last, wantOrigin: lastMod, wantDatabase: "traits",
			wantFormat: files.FormatScript, wantCopies: []string{vanilla, first}, wantReadOnly: true,
		},
		{name: "mod_folder", path: open.Mods[0].Folder, wantOrigin: firstMod},
		{
			name: "agent_folder_script", path: files.Join(open.AgentFolder, traitsPath), wantOrigin: OriginAgentFolder,
			wantFormat: files.FormatText, wantHiding: files.HidingUnmounted,
		},
		{
			name: "agent_folder_markdown", path: files.Join(open.AgentFolder, "AGENTS.md"), wantOrigin: OriginAgentFolder,
			wantFormat: files.FormatMarkdown,
		},
		{name: "outside", path: filepath.Join(t.TempDir(), "a.txt"), wantReadOnly: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			place, err := service.FindPlace(test.path)
			if err != nil {
				t.Fatalf("FindPlace(%q) returned an error: %v", test.path, err)
			}

			var hidingRule files.HidingRule
			if place.Hiding != nil {
				hidingRule = place.Hiding.HidingRule
			}
			if place.Origin != test.wantOrigin || place.Database != test.wantDatabase || place.Format != test.wantFormat ||
				hidingRule != test.wantHiding || (place.ReadOnlyReason != "") != test.wantReadOnly {
				t.Errorf("FindPlace(%q) = %+v, want %+v", test.path, place, test)
			}

			var copies []string
			for _, other := range place.Copies {
				copies = append(copies, other.Path)
			}
			if !slices.Equal(copies, test.wantCopies) {
				t.Errorf("FindPlace(%q) has the copies %q, want %q", test.path, copies, test.wantCopies)
			}
		})
	}
}

func TestService_ListFolder(t *testing.T) {
	service := makeService(t, nil, map[string]string{
		".git/HEAD": "", ".claude/a.md": "", "events/a.txt": "", "a.dds": "", "b.txt": "",
	})
	folder := openWorkspace(t, service).Mods[0].Folder

	tests := []struct {
		options FolderOptions
		want    []string
	}{
		{want: []string{".claude", "events", "a.dds", "b.txt", "descriptor.mod"}},
		{options: FolderOptions{NoDotFolders: true, NoBinaryFiles: true}, want: []string{"events", "b.txt", "descriptor.mod"}},
	}

	for _, test := range tests {
		places, err := service.ListFolder(folder, test.options)
		if err != nil {
			t.Fatalf("ListFolder(%+v) returned an error: %v", test.options, err)
		}

		var got []string
		for _, place := range places {
			got = append(got, filepath.Base(place.Path))
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("ListFolder(%+v) = %q, want %q", test.options, got, test.want)
		}
	}
}

func TestService_VerifyWritable(t *testing.T) {
	service := makeService(t, nil, nil, nil)
	modsFolder := filepath.Dir(service.ListWorkspaces()[0].Mods[0].Folder)
	err := service.config.Edit(app.SectionWorkspaces, func(config *app.Config) error {
		config.Workspaces[0].AgentFolder = modsFolder
		config.Workspaces[0].Mods[1].IsExternal = true

		return nil
	})
	if err != nil {
		t.Fatalf("make the mods' folder the agent folder: %v", err)
	}
	openWorkspace(t, service)

	tests := []struct {
		path    string
		wantErr bool
	}{
		{path: filepath.Join(modsFolder, "plan.md")},
		{path: filepath.Join(modsFolder, firstMod, "a.txt")},
		{path: filepath.Join(modsFolder, lastMod, "a.txt"), wantErr: true},
		{path: filepath.Join(modsFolder, "..", "a.txt"), wantErr: true},
		{path: filepath.Join(modsFolder, "..", ".claude", "skills", "a", "SKILL.md")},
		{path: filepath.Join(modsFolder, "..", ".claude", "settings.json"), wantErr: true},
	}

	for _, test := range tests {
		if err := service.VerifyWritable(test.path); (err != nil) != test.wantErr {
			t.Errorf("VerifyWritable(%q) = %v, want error presence = %t", test.path, err, test.wantErr)
		}
	}
}

func TestService_VerifyCommand(t *testing.T) {
	service := makeService(t, nil, nil)
	gameFolder := filepath.ToSlash(openWorkspace(t, service).Install.Folder)
	modFolder := service.ListWorkspaces()[0].Mods[0].Folder

	tests := []struct {
		command string
		wantErr bool
	}{
		{command: "git status"},
		{command: "rm " + modFolder + "/a.txt"},
		{command: `sed -i s/a/b/ "` + gameFolder + `/game/common/traits/a.txt"`, wantErr: true},
		{command: "del " + strings.ReplaceAll(gameFolder, "/", `\\`), wantErr: true},
		{command: "rm -r " + strings.ReplaceAll(strings.ToUpper(gameFolder), " ", `\ `) + " && ls", wantErr: true},
		{command: "ls " + gameFolder + "2"},
	}

	for _, test := range tests {
		if err := service.VerifyCommand(test.command); (err != nil) != test.wantErr {
			t.Errorf("VerifyCommand(%q) = %v, want error presence = %t", test.command, err, test.wantErr)
		}
	}
}

func TestService_ApplyEdit(t *testing.T) {
	const otherPath = "common/traits/01_traits.txt"

	service := makeService(t,
		map[string]string{"events/feast.txt": "namespace = feast\n"},
		map[string]string{traitsPath: "calm = { }\n", otherPath: "cold = { }\n"},
	)
	open := openWorkspace(t, service)
	folder := open.Mods[0].Folder
	before := readFiles(t, folder)

	// makeWant returns the files before with some changed, or taken out where their text is "-".
	makeWant := func(changed map[string]string) map[string]string {
		want := map[string]string{}
		for _, texts := range []map[string]string{before, changed} {
			maps.Copy(want, texts)
		}
		for relativePath, text := range changed {
			if text == "-" {
				delete(want, relativePath)
			}
		}

		return want
	}

	path, newPath := files.Join(folder, traitsPath), files.Join(folder, "common/traits/more.txt")
	tests := []struct {
		name  string
		parts []loadorder.EditPart
		want  map[string]string
	}{
		{
			name: "edit_two_files",
			parts: []loadorder.EditPart{
				{Work: loadorder.WorkEdit, Path: path, Edits: makeEdits("calm = { }\n", 0, 4, "warm")},
				{Work: loadorder.WorkEdit, Path: files.Join(folder, otherPath), Edits: makeEdits("cold = { }\n", 0, 4, "just")},
			},
			want: makeWant(map[string]string{traitsPath: "warm = { }\n", otherPath: "just = { }\n"}),
		},
		{
			name: "create", parts: []loadorder.EditPart{{Work: loadorder.WorkCreate, Path: newPath, Text: &files.Text{Text: "x"}}},
			want: makeWant(map[string]string{"common/traits/more.txt": "x"}),
		},
		{
			name: "copy_from_the_game",
			parts: []loadorder.EditPart{{
				Work: loadorder.WorkCopy, Path: files.Join(open.Install.Folder, "game/events/feast.txt"),
				NewPath: files.Join(folder, "events/feast.txt"),
			}},
			want: makeWant(map[string]string{"events/feast.txt": "namespace = feast\n"}),
		},
		{
			name: "move", parts: []loadorder.EditPart{{Work: loadorder.WorkMove, Path: path, NewPath: newPath}},
			want: makeWant(map[string]string{traitsPath: "-", "common/traits/more.txt": "calm = { }\n"}),
		},
		{
			name: "move_folder", parts: []loadorder.EditPart{{
				Work: loadorder.WorkMove, Path: files.Join(folder, "common/traits"), NewPath: files.Join(folder, "common/perks"),
			}},
			want: makeWant(map[string]string{
				traitsPath: "-", otherPath: "-",
				"common/perks/00_traits.txt": "calm = { }\n", "common/perks/01_traits.txt": "cold = { }\n",
			}),
		},
		{
			name: "delete_folder", parts: []loadorder.EditPart{{Work: loadorder.WorkDelete, Path: files.Join(folder, "common")}},
			want: makeWant(map[string]string{traitsPath: "-", otherPath: "-"}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			edit := loadorder.FileEdit{Label: test.name, Parts: test.parts}

			// Done, undone, done again and undone again, each by what the one before returned.
			for _, want := range []map[string]string{test.want, before, test.want, before} {
				undo, err := service.ApplyEdit(edit)
				if err != nil {
					t.Fatalf("ApplyEdit(%+v) returned an error: %v", edit, err)
				}
				if diff := cmp.Diff(want, readFiles(t, folder)); diff != "" {
					t.Fatalf("ApplyEdit(%+v) files mismatch (-want +got):\n%s", edit, diff)
				}
				if undo.Label != test.name {
					t.Errorf("ApplyEdit() returned the label %q, want %q", undo.Label, test.name)
				}

				edit = undo
			}
		})
	}

	if got := listTraits(service.FindOpenWorkspace()); !slices.Equal(got, []string{"calm", "cold"}) {
		t.Errorf("after every edit was undone the traits are %q, want calm and cold", got)
	}
}

func TestService_ApplyEditCreateFolder(t *testing.T) {
	service := makeService(t, nil, nil)
	folder := findModFile(openWorkspace(t, service), 0, "gfx/interface")

	undo, err := service.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{{Work: loadorder.WorkCreateFolder, Path: folder}}})
	if err != nil || !files.IsFolder(folder) {
		t.Fatalf("ApplyEdit() of a new folder = %v, want %s on disk", err, folder)
	}
	if _, err := service.ApplyEdit(undo); err != nil || files.IsFolder(folder) {
		t.Errorf("ApplyEdit() of the undo = %v, want %s gone", err, folder)
	}
}

func TestService_ApplyEditError(t *testing.T) {
	service := makeService(t,
		map[string]string{traitsPath: "brave = { }\n"},
		map[string]string{traitsPath: "calm = { }\n", "events/a.txt": ""},
	)
	open := openWorkspace(t, service)
	folder := open.Mods[0].Folder
	vanilla, path := files.Join(open.Install.Folder, "game/"+traitsPath), files.Join(folder, traitsPath)
	before := readFiles(t, folder)

	tests := []struct {
		name string
		last loadorder.EditPart
	}{
		{name: "create_over_a_file", last: loadorder.EditPart{Work: loadorder.WorkCreate, Path: path}},
		{name: "move_over_a_file", last: loadorder.EditPart{Work: loadorder.WorkMove, Path: files.Join(folder, "events/a.txt"), NewPath: path}},
		{name: "edit_of_another_text", last: loadorder.EditPart{Work: loadorder.WorkEdit, Path: path, Edits: makeEdits("cold\n", 0, 1, "x")}},
		{name: "delete_from_the_game", last: loadorder.EditPart{Work: loadorder.WorkDelete, Path: vanilla}},
		{name: "move_out_of_the_game", last: loadorder.EditPart{Work: loadorder.WorkMove, Path: vanilla, NewPath: files.Join(folder, "a.txt")}},
		{name: "move_into_the_game", last: loadorder.EditPart{Work: loadorder.WorkMove, Path: path, NewPath: vanilla + ".txt"}},
		{name: "path_out_of_the_mod", last: loadorder.EditPart{Work: loadorder.WorkCreate, Path: folder + "/../a.txt"}},
		{name: "unknown_work", last: loadorder.EditPart{Work: "burn", Path: path}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// The first two parts can be done, so they have to be undone.
			undo, err := service.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{
				{Work: loadorder.WorkCreate, Path: files.Join(folder, "common/new.txt")},
				{Work: loadorder.WorkMove, Path: files.Join(folder, "events"), NewPath: files.Join(folder, "moved")},
				{Work: loadorder.WorkMove, Path: files.Join(folder, "moved"), NewPath: files.Join(folder, "events")},
				test.last,
			}})
			if err == nil || len(undo.Parts) != 0 {
				t.Errorf("ApplyEdit() = %+v, %v, want an error and nothing to undo", undo, err)
			}
			if diff := cmp.Diff(before, readFiles(t, folder)); diff != "" {
				t.Errorf("after an error the files mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_ApplyEditOpenText(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	open := openWorkspace(t, service)
	path := findModFile(open, 0, traitsPath)
	openTab(t, service, path)
	typeText(t, service, path, "x")

	moved := findModFile(open, 0, "common/perks/00_traits.txt")
	undo, err := service.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{
		{Work: loadorder.WorkEdit, Path: path, Edits: makeEdits("xcalm = { }\n", 0, 1, "")},
		{Work: loadorder.WorkEdit, Path: path, Edits: makeEdits("calm = { }\n", 0, 4, "warm")},
		{Work: loadorder.WorkMove, Path: findModFile(open, 0, "common/traits"), NewPath: findModFile(open, 0, "common/perks")},
	}})
	if err != nil {
		t.Fatalf("ApplyEdit() returned an error: %v", err)
	}
	if got := openTab(t, service, moved); got.Text.Text != "warm = { }\n" || !got.IsUnsaved || got.IsStale {
		t.Errorf("after ApplyEdit() the open text is %+v, want warm, unsaved, at its new path", got)
	}
	if got := readFile(t, moved); got != "calm = { }\n" {
		t.Errorf("ApplyEdit() of an open text wrote %q to the disk", got)
	}

	if _, err := service.ApplyEdit(undo); err != nil {
		t.Fatalf("ApplyEdit() of the undo returned an error: %v", err)
	}
	if got := openTab(t, service, path); got.Text.Text != "xcalm = { }\n" || !got.IsUnsaved {
		t.Errorf("after the undo the open text is %+v, want it as it was typed", got)
	}
}

func TestService_ApplyEditDeleteMod(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	folder := openWorkspace(t, service).Mods[0].Folder

	undo, err := service.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{{Work: loadorder.WorkDelete, Path: folder}}})
	if err != nil {
		t.Fatalf("ApplyEdit() returned an error: %v", err)
	}
	if open := service.FindOpenWorkspace(); !open.Mods[0].IsMissing || len(listTraits(open)) != 0 {
		t.Errorf("after its folder was deleted the mod is %+v, want it missing", open.Mods[0])
	}

	if _, err := service.ApplyEdit(undo); err != nil {
		t.Fatalf("ApplyEdit() of the undo returned an error: %v", err)
	}
	if open := service.FindOpenWorkspace(); open.Mods[0].IsMissing || !slices.Equal(listTraits(open), []string{"calm"}) {
		t.Errorf("after the undo the mod is %+v, want it back with its trait", open.Mods[0])
	}
}

func TestService_ApplyAgentEdit(t *testing.T) {
	const text = "calm = { }\n"
	tests := []struct {
		name        string
		typed       string // in a tab, before the edit
		isOpen      bool
		wantText    string
		wantOnDisk  string
		wantUnsaved bool
	}{
		{name: "closed", wantText: "warm = { }\n", wantOnDisk: "warm = { }\n"},
		{name: "open", isOpen: true, wantText: "warm = { }\n", wantOnDisk: "warm = { }\n"},
		{
			name: "unsaved", isOpen: true, typed: "x",
			wantText: "xwarm = { }\n", wantOnDisk: text, wantUnsaved: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := makeService(t, nil, map[string]string{traitsPath: text})
			path := findModFile(openWorkspace(t, service), 0, traitsPath)
			if test.isOpen {
				openTab(t, service, path)
				typeText(t, service, path, test.typed)
			}
			takeUserEdits(t, service)

			start := len(test.typed)
			edits := makeEdits(test.typed+text, start, start+4, "warm")
			undo, err := service.ApplyAgentEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{
				{Work: loadorder.WorkEdit, Path: path, Edits: edits},
			}})
			if err != nil {
				t.Fatalf("ApplyAgentEdit() returned an error: %v", err)
			}

			if got := readFile(t, path); got != test.wantOnDisk {
				t.Errorf("ApplyAgentEdit() left %q on the disk, want %q", got, test.wantOnDisk)
			}
			if got := openTab(t, service, path); got.Text.Text != test.wantText || got.IsUnsaved != test.wantUnsaved || got.IsStale {
				t.Errorf("after ApplyAgentEdit() the text is %+v, want %q, unsaved: %t", got, test.wantText, test.wantUnsaved)
			}
			if got := takeUserEdits(t, service); len(got) != 0 {
				t.Errorf("ApplyAgentEdit() is told as the user's: %+v", got)
			}

			if _, err := service.ApplyAgentEdit(undo); err != nil {
				t.Fatalf("ApplyAgentEdit() of the undo returned an error: %v", err)
			}
			if got := readFile(t, path); got != text {
				t.Errorf("the undo left %q on the disk, want %q", got, text)
			}
		})
	}
}

func TestService_TakeUserEdits(t *testing.T) {
	const otherPath = "common/traits/01_traits.txt"
	service := makeService(t, nil, map[string]string{traitsPath: "a", otherPath: "b"})
	open := openWorkspace(t, service)
	path, other, moved := findModFile(open, 0, traitsPath), findModFile(open, 0, otherPath), findModFile(open, 0, "moved.txt")
	openTab(t, service, path)
	openTab(t, service, other)

	typeText(t, service, path, "x")
	typeText(t, service, other, "y")
	if _, err := service.EditText(path, 1, []TextEdit{{Range: makeRange(1, 1, 1, 1), Text: "z"}}); err != nil {
		t.Fatalf("EditText() returned an error: %v", err)
	}
	move := loadorder.EditPart{Work: loadorder.WorkMove, Path: other, NewPath: moved}
	if _, err := service.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{move}}); err != nil {
		t.Fatalf("ApplyEdit() returned an error: %v", err)
	}

	// Another program changes the first under its typed text, which is then saved over it.
	writeFile(t, "", path, "c")
	if err := service.SaveTexts([]TextSave{{Path: path, DiskHash: hashOf(t, path)}}); err != nil {
		t.Fatalf("SaveTexts() returned an error: %v", err)
	}
	if err := service.ResetText(path); err != nil {
		t.Fatalf("ResetText() returned an error: %v", err)
	}

	want := []UserEdit{
		{Work: loadorder.WorkEdit, Path: path, Before: "a", After: "zxa"},
		{Work: loadorder.WorkEdit, Path: other, Before: "b", After: "yb"},
		{Work: loadorder.WorkMove, Path: other, NewPath: moved},
		{Work: loadorder.WorkEdit, Path: path, Before: "c", After: "zxa"},
	}
	if diff := cmp.Diff(want, takeUserEdits(t, service)); diff != "" {
		t.Errorf("TakeUserEdits() mismatch (-want +got):\n%s", diff)
	}
	if got := takeUserEdits(t, service); len(got) != 0 {
		t.Errorf("TakeUserEdits() again = %+v, want none", got)
	}
}

func TestOpenWorkspace_ListOwnFolders(t *testing.T) {
	service := makeService(t, nil, nil, nil)
	if _, err := service.CreateAgentFolder(); err == nil {
		t.Error("CreateAgentFolder() with no workspace open returned no error")
	}

	mods := slices.Clone(service.config.Config().Workspaces[0].Mods)
	mods[0].IsExternal = true
	if err := service.SaveMods(workspaceID, mods); err != nil {
		t.Fatalf("SaveMods() returned an error: %v", err)
	}

	open := openWorkspace(t, service)
	want := []string{mods[1].Folder}
	if got := open.ListOwnFolders(); !slices.Equal(got, want) {
		t.Errorf("ListOwnFolders() with no agent folder = %q, want %q", got, want)
	}

	agentFolder, err := service.CreateAgentFolder()
	if err != nil {
		t.Fatalf("CreateAgentFolder() returned an error: %v", err)
	}
	want = []string{agentFolder, mods[1].Folder}
	if got := open.ListOwnFolders(); !slices.Equal(got, want) {
		t.Errorf("ListOwnFolders() = %q, want %q", got, want)
	}
}

func TestListDotFolders(t *testing.T) {
	folder := t.TempDir()
	for _, relativePath := range []string{".claude/a.md", ".agents/a.md", ".cache/a.md", "common/a.txt"} {
		writeFile(t, folder, relativePath, "")
	}
	writeFile(t, folder, ".github", "")

	want := []string{filepath.Join(folder, ".agents"), filepath.Join(folder, ".claude")}
	if got := ListDotFolders(folder); !slices.Equal(got, want) {
		t.Errorf("ListDotFolders() = %q, want %q", got, want)
	}
}

func TestService_AllowPath(t *testing.T) {
	service := makeService(t, nil, nil)
	open := openWorkspace(t, service)
	allowed := filepath.Join(t.TempDir(), "notes.txt")
	gameFile := filepath.Join(open.Install.Folder, "game", "a.txt")

	if err := service.VerifyWritable(allowed); err == nil {
		t.Errorf("VerifyWritable(%q) before it is allowed returned no error", allowed)
	}

	service.AllowPath(allowed)
	service.AllowPath(gameFile)
	if err := service.VerifyWritable(allowed); err != nil {
		t.Errorf("VerifyWritable(%q) once it is allowed returned an error: %v", allowed, err)
	}
	if err := service.VerifyWritable(gameFile); err == nil {
		t.Errorf("VerifyWritable(%q) of a file of the game returned no error", gameFile)
	}

	openWorkspace(t, service)
	if err := service.VerifyWritable(allowed); err != nil {
		t.Errorf("VerifyWritable(%q) in a workspace opened later returned an error: %v", allowed, err)
	}
}

func takeUserEdits(t *testing.T, service *Service) []UserEdit {
	t.Helper()

	_, edits, err := service.TakeUserEdits()
	if err != nil {
		t.Fatalf("TakeUserEdits() returned an error: %v", err)
	}

	return edits
}

// hashOf returns the hash of a file's content.
func hashOf(t *testing.T, path string) string {
	t.Helper()

	text, err := files.ReadText(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return text.ContentHash
}

// makeEdits returns one edit of a text.
func makeEdits(text string, start, end int, replacement string) jomini.Edits {
	return jomini.Edits{
		Hash:  jomini.HashText(text),
		Edits: []jomini.Edit{{Span: jomini.Span{Start: start, End: end}, Text: replacement}},
	}
}

// readFiles returns the content of every file below a folder, by its relative path.
func readFiles(t *testing.T, folder string) map[string]string {
	t.Helper()

	contents := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, child os.DirEntry, err error) error {
		if err == nil && !child.IsDir() {
			relativePath, _ := files.ToRelativePath(folder, path)
			contents[relativePath] = readFile(t, path)
		}

		return err
	})
	if err != nil {
		t.Fatalf("list the files of %s: %v", folder, err)
	}

	return contents
}
