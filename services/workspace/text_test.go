package workspace

import (
	"os"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

func TestService_EditText(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\ncold = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)
	sent := followEvent(t, service, EventTextChanged)

	// Two carets, the last first, as an editor gives them.
	edits := []TextEdit{
		{Range: makeRange(2, 1, 2, 5), Text: "just"},
		{Range: makeRange(1, 1, 1, 5), Text: "warm"},
	}
	textState, err := service.EditText(path, 0, edits)
	if err != nil || textState.Version != 1 || !textState.IsUnsaved || textState.IsStale {
		t.Fatalf("EditText() = %+v, %v, want version 1, unsaved and not stale", textState, err)
	}

	want := TextChange{
		TextState: textState, Path: path, Encoding: files.EncodingUTF8, Edits: []TextEdit{edits[1], edits[0]},
	}
	if diff := cmp.Diff(want, waitFor(t, sent)); diff != "" {
		t.Errorf("EventTextChanged mismatch (-want +got):\n%s", diff)
	}
	if got, want := listTraits(service.FindOpenWorkspace()), []string{"just", "warm"}; !slices.Equal(got, want) {
		t.Errorf("after EditText() the traits are %q, want %q", got, want)
	}
	if got := readFile(t, path); got != "calm = { }\ncold = { }\n" {
		t.Errorf("EditText() wrote %q to the disk", got)
	}

	if _, err := service.EditText(path, 0, edits); err == nil {
		t.Error("EditText() of a version before returned no error, want one")
	}
}

func TestService_EditTextBack(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)

	typeText(t, service, path, "x")
	if got := service.ListUnsavedTexts(); !slices.Equal(got, []string{path}) {
		t.Errorf("ListUnsavedTexts() = %q, want %q", got, path)
	}

	textState, err := service.EditText(path, 1, []TextEdit{{Range: makeRange(1, 1, 1, 2)}})
	if err != nil || textState.IsUnsaved {
		t.Errorf("EditText() of a change typed back = %+v, %v, want nothing unsaved", textState, err)
	}
}

func TestService_EditTextReadOnly(t *testing.T) {
	service := makeService(t, map[string]string{traitsPath: "brave = { }\n"})
	open := openWorkspace(t, service)
	path := files.Join(open.Install.Folder, "game/"+traitsPath)
	openTab(t, service, path)

	if _, err := service.EditText(path, 0, []TextEdit{{Range: makeRange(1, 1, 1, 1), Text: "x"}}); err == nil {
		t.Error("EditText() of a file of the game returned no error, want one")
	}
}

func TestService_SaveTexts(t *testing.T) {
	const localizationPath = "localization/english/a_l_english.yml"

	tests := []struct {
		name         string
		relativePath string
		before       string
		encoding     files.Encoding
		want         string
	}{
		{name: "script", relativePath: traitsPath, before: "é", want: "xé"},
		{name: "other_encoding", relativePath: traitsPath, before: "é", encoding: files.EncodingWindows1252, want: "x\xE9"},
		{name: "localization", relativePath: localizationPath, before: "l_english:\n", want: "\xEF\xBB\xBFxl_english:\n"},
		{name: "empty_script", relativePath: traitsPath, want: "\xEF\xBB\xBFx"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := makeService(t, nil, map[string]string{test.relativePath: test.before})
			path := findModFile(openWorkspace(t, service), 0, test.relativePath)
			openTab(t, service, path)
			typeText(t, service, path, "x")

			if changed, err := service.SaveTexts([]string{path}, test.encoding, nil); err != nil || len(changed) != 0 {
				t.Fatalf("SaveTexts() = %q, %v, want no path and no error", changed, err)
			}
			if got := readFile(t, path); got != test.want {
				t.Errorf("SaveTexts() wrote %q, want %q", got, test.want)
			}
			if got := openTab(t, service, path); got.IsUnsaved || got.IsStale || got.Version != 1 {
				t.Errorf("after SaveTexts() the text is %+v, want version 1, saved and not stale", got.TextState)
			}
		})
	}
}

func TestService_SaveTextsChangedOnDisk(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)
	typeText(t, service, path, "x")

	sent := followEvent(t, service, EventTextChanged)
	writeFile(t, "", path, "cold = { }\n")

	save := func(when string) {
		changed, err := service.SaveTexts([]string{path}, "", nil)
		if err != nil || !slices.Equal(changed, []string{path}) {
			t.Errorf("SaveTexts() %s = %q, %v, want the file's path and no error", when, changed, err)
		}
		if got := readFile(t, path); got != "cold = { }\n" {
			t.Errorf("SaveTexts() %s left %q, want what the other program wrote", when, got)
		}
	}
	save("before the change was told")

	textChange := waitFor(t, sent).(TextChange)
	if !textChange.IsStale || !textChange.IsUnsaved || len(textChange.Edits) != 0 {
		t.Errorf("after the file changed under unsaved text EventTextChanged carries %+v, want it stale with no edit", textChange)
	}

	save("once the change was told")
	if changed, err := service.SaveTexts([]string{path}, "", []string{path}); err != nil || len(changed) != 0 {
		t.Errorf("SaveTexts() told to write over the file = %q, %v, want no path and no error", changed, err)
	}
	if got := readFile(t, path); got != "xcalm = { }\n" {
		t.Errorf("SaveTexts() told to write over the file left %q, want the text typed", got)
	}
}

func TestService_ResetText(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)
	typeText(t, service, path, "x")

	if err := service.ResetText(path); err != nil {
		t.Fatalf("ResetText() returned an error: %v", err)
	}
	if got := openTab(t, service, path); got.Text.Text != "calm = { }\n" || got.IsUnsaved || got.Version != 2 {
		t.Errorf("after ResetText() the text is %+v, want the disk's, saved, at version 2", got)
	}
}

func TestService_CloseText(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)
	typeText(t, service, path, "x")

	service.CloseText(path)
	if got := openTab(t, service, path); got.Text.Text != "xcalm = { }\n" || !got.IsUnsaved {
		t.Errorf("OpenText() of a closed unsaved text = %+v, want it as it was left", got)
	}

	if err := service.ResetText(path); err != nil {
		t.Fatalf("ResetText() returned an error: %v", err)
	}
	service.CloseText(path)
	if open := service.FindOpenWorkspace(); len(open.texts) != 0 || len(open.LoadOrder.Documents) != 0 {
		t.Errorf("after the last tab closed PMT keeps %d texts, want 0", len(open.texts))
	}
}

func TestOpenWorkspace_ReadNewestText(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	path := findModFile(openWorkspace(t, service), 0, traitsPath)
	openTab(t, service, path)
	typeText(t, service, path, "x")
	open := service.FindOpenWorkspace()

	read := func(when, want string) {
		if got, err := open.ReadNewestText(path); err != nil || got.Text != want {
			t.Errorf("ReadNewestText() of %s = %q, %v, want %q", when, got.Text, err, want)
		}
	}

	read("a typed text", "xcalm = { }\n")
	writeFile(t, "", path, "cold = { }\n")
	read("a typed text another program wrote under", "cold = { }\n")
	if err := os.Remove(path); err != nil {
		t.Fatalf("delete the file: %v", err)
	}
	read("a typed text whose file is gone", "")
}

func TestOpenWorkspace_refreshTexts(t *testing.T) {
	tests := []struct {
		name   string
		before string
		after  string
		want   []TextEdit
	}{
		{
			name: "line_in_the_middle", before: "a\nb\nc\n", after: "a\nx\nc\n",
			want: []TextEdit{{Range: makeRange(2, 1, 3, 1), Text: "x\n"}},
		},
		{name: "line_at_the_end", before: "a\n", after: "a\nb\n", want: []TextEdit{{Range: makeRange(2, 1, 2, 1), Text: "b\n"}}},
		{name: "no_last_line_ending", before: "a", after: "a\nb", want: []TextEdit{{Range: makeRange(1, 1, 1, 2), Text: "a\nb"}}},
		{name: "empty", before: "", after: "a\n", want: []TextEdit{{Range: makeRange(1, 1, 1, 1), Text: "a\n"}}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := makeService(t, nil, map[string]string{traitsPath: test.before})
			open := openWorkspace(t, service)
			path := findModFile(open, 0, traitsPath)
			openTab(t, service, path)

			writeFile(t, "", path, test.after)
			texts, textChanges := service.FindOpenWorkspace().refreshTexts([]files.FileChange{{Path: open.Mods[0].Folder}})
			if len(textChanges) != 1 {
				t.Fatalf("refreshTexts() returned %d changes, want 1", len(textChanges))
			}
			if diff := cmp.Diff(test.want, textChanges[0].Edits); diff != "" {
				t.Errorf("refreshTexts() edits mismatch (-want +got):\n%s", diff)
			}

			text := texts[files.FoldPath(path)]
			textState := text.toState()
			if text.document.Text.Text != test.after || textState.IsUnsaved || textState.IsStale {
				t.Errorf("refreshTexts() left %q, %+v, want %q, saved and not stale", text.document.Text.Text, textState, test.after)
			}
		})
	}
}

// openTab opens a text of the open workspace for a tab.
func openTab(t *testing.T, service *Service, path string) OpenText {
	t.Helper()

	opened, err := service.OpenText(path)
	if err != nil {
		t.Fatalf("OpenText(%q) returned an error: %v", path, err)
	}

	return opened
}

// typeText types at the beginning of an open text nothing was typed in.
func typeText(t *testing.T, service *Service, path, text string) {
	t.Helper()

	if _, err := service.EditText(path, 0, []TextEdit{{Range: makeRange(1, 1, 1, 1), Text: text}}); err != nil {
		t.Fatalf("EditText(%q) returned an error: %v", path, err)
	}
}

func makeRange(startLine, startColumn, endLine, endColumn int) jomini.Range {
	return jomini.Range{StartLine: startLine, StartColumn: startColumn, EndLine: endLine, EndColumn: endColumn}
}
