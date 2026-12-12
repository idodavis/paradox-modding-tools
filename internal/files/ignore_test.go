package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadIgnoreRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	if err := os.WriteFile(path, []byte("# made by git\r\n*.dds  \r\n!keep/\r\n"), 0o644); err != nil {
		t.Fatalf("write the file of rules: %v", err)
	}

	got, err := ReadIgnoreRules(path)
	if err != nil {
		t.Fatalf("ReadIgnoreRules() returned an error: %v", err)
	}

	want := IgnoreRules{
		{File: path, Line: 2, Text: "*.dds", glob: "*.dds"},
		{File: path, Line: 3, Text: "!keep/", glob: "keep", negated: true, folderOnly: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ReadIgnoreRules() = %+v, want %+v", got, want)
	}
}

func TestReadIgnoreRulesMissing(t *testing.T) {
	got, err := ReadIgnoreRules(filepath.Join(t.TempDir(), ".gitignore"))
	if err != nil || got != nil {
		t.Errorf("ReadIgnoreRules() of a file that is not there = %+v, %v, want nil, nil", got, err)
	}
}

func TestIgnoreRules_Match(t *testing.T) {
	text := "# comment\n\n*.dds\n!keep.dds\n/thumbnail.png\nbuild/\ndocs/**/*.md\n**/generated\n" +
		"assets/\n!assets/keep.txt\n {a,b}.txt\n"
	ignoreRules := ParseIgnoreRules(".workshop-ignore", text)

	byLine := map[int]IgnoreRule{}
	for _, ignoreRule := range ignoreRules {
		byLine[ignoreRule.Line] = ignoreRule
	}

	tests := []struct {
		relativePath string
		folder       bool
		wantLine     int
		want         bool
	}{
		{relativePath: "gfx/a.dds", wantLine: 3, want: true},
		{relativePath: "gfx/keep.dds", wantLine: 4, want: false},
		{relativePath: "thumbnail.png", wantLine: 5, want: true},
		{relativePath: "gfx/thumbnail.png"},
		{relativePath: "build", folder: true, wantLine: 6, want: true},
		{relativePath: "build"},
		{relativePath: "build/out.txt", wantLine: 6, want: true},
		{relativePath: "src/build", folder: true, wantLine: 6, want: true},
		{relativePath: "docs/a/b/c.md", wantLine: 7, want: true},
		{relativePath: "docs/c.md", wantLine: 7, want: true},
		{relativePath: "x/docs/c.md"},
		{relativePath: "a/b/generated", folder: true, wantLine: 8, want: true},
		{relativePath: "generated", wantLine: 8, want: true},
		{relativePath: "assets/keep.txt", wantLine: 9, want: true},
		{relativePath: "a.txt"},
		{relativePath: " {a,b}.txt", wantLine: 11, want: true},
	}

	for _, test := range tests {
		got, ok := ignoreRules.Match(test.relativePath, test.folder)
		if want := byLine[test.wantLine]; got != want || ok != test.want {
			t.Errorf("Match(%q, %t) = %+v, %t, want %+v, %t", test.relativePath, test.folder, got, ok, want, test.want)
		}
	}
}

func TestIgnoreRules_MatchNone(t *testing.T) {
	var none IgnoreRules

	if got, ok := none.Match("gfx/a.dds", false); got != (IgnoreRule{}) || ok {
		t.Errorf("Match() of no rules = %+v, %t, want the zero rule, false", got, ok)
	}
}
