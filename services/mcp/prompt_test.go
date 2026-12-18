package mcp

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/jomini"
)

func TestService_BuildPrompt(t *testing.T) {
	finding := document.Finding{
		Check: "unresolved-reference", Sentence: []document.SentencePart{{Text: "Nothing in traits is named clam."}},
		Sites: []document.Site{{Path: "a.txt", Range: jomini.Range{StartLine: 2, StartColumn: 5}}},
	}

	tests := []struct {
		name  string
		facts PromptFacts
		want  string
	}{
		{
			name:  "fix-findings",
			facts: PromptFacts{Findings: []document.Finding{finding, finding}},
			want: "Fix these problems, which PMT's checks found:\n\n" +
				"- a.txt:2:5 (unresolved-reference): Nothing in traits is named clam.\n" +
				"- a.txt:2:5 (unresolved-reference): Nothing in traits is named clam.\n\n" +
				"Change only what each one needs, and judge the files again with judge_file before you finish.",
		},
		{
			name:  "draft-commit-message",
			facts: PromptFacts{Diff: "-a {findings}\n+b"},
			want: "Write the git commit message for the staged diff below. Give a subject line of at most 72 characters, " +
				"then, only if the change needs explaining, a blank line and a short body. Answer with the message alone: no " +
				"quotes, no code block, no trailer such as Co-Authored-By, no other words. Use no tool.\n\n-a {findings}\n+b",
		},
	}

	service := &Service{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := service.BuildPrompt(test.name, test.facts)
			if err != nil {
				t.Fatalf("BuildPrompt(%q, %+v) returned an error: %v", test.name, test.facts, err)
			}
			if got != test.want {
				t.Errorf("BuildPrompt(%q, %+v) = %q, want %q", test.name, test.facts, got, test.want)
			}
		})
	}

	if got, err := service.BuildPrompt("gone", PromptFacts{}); err == nil {
		t.Errorf("BuildPrompt(%q) = %q, want an error", "gone", got)
	}
}

func TestService_BuildPromptLongDiff(t *testing.T) {
	// Each letter is two bytes, and the limit falls inside one of them.
	got, err := (&Service{}).BuildPrompt("draft-commit-message", PromptFacts{Diff: "a" + strings.Repeat("é", 40_000)})
	if err != nil {
		t.Fatalf("BuildPrompt() returned an error: %v", err)
	}

	_, diff, _ := strings.Cut(got, "Use no tool.\n\n")
	if want := "a" + strings.Repeat("é", 29_999) + "\n\nThe diff goes on, and is cut here."; diff != want {
		t.Errorf("BuildPrompt() ends with a diff of %d bytes, want %d", len(diff), len(want))
	}
}

func TestAddPrompts(t *testing.T) {
	service, _ := makeService(t, nil)
	client := connect(t, service)

	for _, prompt := range service.ListPrompts() {
		got, err := client.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: prompt.Name})
		if hasChip := prompt.Chip != ""; hasChip != (err == nil) {
			t.Errorf("the server gives the prompt %s: %v, want it only where it has a chip", prompt.Name, err)
		}
		if err == nil && got.Messages[0].Content.(*sdk.TextContent).Text != prompt.Text {
			t.Errorf("the server's prompt %s is %+v, want %q", prompt.Name, got.Messages[0].Content, prompt.Text)
		}
	}
}
