package agent

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestPlaceholderValues_fill(t *testing.T) {
	folder, empty := t.TempDir(), t.TempDir()
	skills := filepath.Join(folder, ".claude", "skills")
	writeFile(t, skills, "a/SKILL.md", "")
	values := placeholderValues{
		texts: map[string]string{"home": folder, "session": "one"},
		lists: map[string][]string{"folders": {empty, folder}, "allowed": {"git", "ls"}, "denied": nil},
	}

	tests := []struct {
		value any
		want  any
	}{
		{value: true, want: true},
		{value: "run {session}", want: "run one"},
		{value: "{home/plans}", want: filepath.Join(folder, "plans")},
		{value: "{allowed}", want: "git,ls"},
		{value: "{folders/.claude/skills}", want: skills},
		{value: []any{"a", "Bash({allowed}:*)", "Bash({denied}:*)"}, want: []any{"a", "Bash(git:*)", "Bash(ls:*)"}},
		{
			value: map[string]any{"entries": []any{
				map[string]any{"path": "{folders/.claude/skills}", "local": true}, map[string]any{"path": "~/skills"},
			}},
			want: map[string]any{"entries": []any{
				map[string]any{"path": skills, "local": true}, map[string]any{"path": "~/skills"},
			}},
		},
		{value: []any{"{denied}"}, want: []any{}},
	}

	for _, test := range tests {
		if diff := cmp.Diff(test.want, values.fill(test.value)); diff != "" {
			t.Errorf("fill(%v) mismatch (-want +got):\n%s", test.value, diff)
		}
	}
}

func TestPlaceholderValues_fillVariables(t *testing.T) {
	values := placeholderValues{lists: map[string][]string{"mods": nil}}

	got := values.fillVariables(map[string]string{"USE_CLI": "0", "SKILLS": "{mods/.agents/skills}"})
	if want := []string{"USE_CLI=0"}; !slices.Equal(got, want) {
		t.Errorf("fillVariables() = %q, want %q without the one that has no value", got, want)
	}
}
