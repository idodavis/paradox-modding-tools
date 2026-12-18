package agent

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestOfferedAgents(t *testing.T) {
	service, _ := makeService(t, nil)

	for _, agent := range offeredAgents {
		values := service.resolvePlaceholders(&agent, StartedAgent{})
		for _, name := range []string{"url", "token", "session"} {
			values.texts[name] = name
		}

		for _, match := range placeholder.FindAllStringSubmatch(fmt.Sprintf("%+v %+v", agent, agent.deletion), -1) {
			name, _, _ := strings.Cut(match[1], "/")
			_, isText := values.texts[name]
			_, isList := values.lists[name]
			if !isText && !isList {
				t.Errorf("%s has the placeholder %s, which PMT fills with nothing", agent.ID, match[0])
			}
		}
	}
}

func TestLookupOffered(t *testing.T) {
	claude, err := lookupOffered("claude-acp")
	if err != nil || claude.Name != "Claude" || !claude.NeedsNode || !claude.HasFolderRules {
		t.Errorf("lookupOffered(claude-acp) = %+v, %v, want Claude, on Node and with rules for folders", claude, err)
	}

	if _, err := lookupOffered("gone"); err == nil {
		t.Error("lookupOffered() of an agent PMT does not offer returned no error")
	}
}

func TestListHomePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	want := []string{
		filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(home, ".codex", "AGENTS.md"),
		filepath.Join(home, ".copilot", "copilot-instructions.md"), filepath.Join(home, ".gemini", "GEMINI.md"),
	}
	if got := ListHomePaths(); !slices.Equal(got, want) {
		t.Errorf("ListHomePaths() = %q, want %q", got, want)
	}
}

func TestListRegistrations(t *testing.T) {
	const url, token = "http://127.0.0.1:47820/mcp", "secret"

	want := []Registration{
		{
			AgentID: "claude-acp", Name: "Claude",
			Text: `claude mcp add --transport http pmt ` + url + ` --header "Authorization: Bearer secret"`,
		},
		{
			AgentID: "codex-acp", Name: "Codex",
			Text: "[mcp_servers.pmt]\nurl = \"" + url + "\"\nhttp_headers = { Authorization = \"Bearer secret\" }",
		},
		{
			AgentID: "github-copilot-cli", Name: "GitHub Copilot",
			Text: `copilot mcp add --transport http pmt ` + url + ` --header "Authorization: Bearer secret"`,
		},
		{
			AgentID: "antigravity-acp", Name: "Google Antigravity",
			Text: `agy mcp add --header "Authorization: Bearer secret" pmt ` + url,
		},
	}
	if diff := cmp.Diff(want, ListRegistrations(url, token)); diff != "" {
		t.Errorf("ListRegistrations() mismatch (-want +got):\n%s", diff)
	}
}

func TestToRulePath(t *testing.T) {
	tests := []struct {
		agent OfferedAgent
		path  string
		want  string
	}{
		{path: "/games/ck3", want: "/games/ck3"},
		{agent: OfferedAgent{hasDriveFolders: true}, path: "/games/ck3", want: "/games/ck3"},
		{
			agent: OfferedAgent{pathReplacements: map[string]string{"(": "?", ")": "?"}},
			path:  "/Program Files (x86)/ck3", want: "/Program Files ?x86?/ck3",
		},
	}

	for _, test := range tests {
		if got := toRulePath(&test.agent, test.path); got != test.want {
			t.Errorf("toRulePath(%q) = %q, want %q", test.path, got, test.want)
		}
	}
}
