package agent

import "testing"

func TestToRulePathDrive(t *testing.T) {
	const path = `C:\Program Files (x86)\ck3`

	tests := []struct {
		id   string
		want string
	}{
		{id: "claude-acp", want: "/c/Program Files (x86)/ck3"},
		{id: "github-copilot-cli", want: "C:/Program Files ?x86?/ck3"},
		{id: "antigravity-acp", want: "C:/Program Files (x86)/ck3"},
	}

	for _, test := range tests {
		agent, err := lookupOffered(test.id)
		if err != nil {
			t.Fatalf("lookupOffered(%q) returned an error: %v", test.id, err)
		}
		if got := toRulePath(agent, path); got != test.want {
			t.Errorf("toRulePath(%q) of %s = %q, want %q", path, test.id, got, test.want)
		}
	}
}
