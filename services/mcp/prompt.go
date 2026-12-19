package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"paradox-modding-tools/internal/document"
)

// A Prompt is a task PMT has written for an agent.
type Prompt struct {
	Name  string `json:"name"`
	Title string `json:"title"`

	// Text has {findings} or {diff} where that fact of a PromptFacts stands.
	Text string `json:"text"`

	// Chip is what the user attaches to it: file, page, mod or event. It is "" for one whose text
	// has its facts.
	Chip string `json:"chip"`

	// Pages are the pages that offer it.
	Pages []string `json:"pages"`

	// ChangesFiles is whether it asks the agent to change files.
	ChangesFiles bool `json:"changesFiles"`
}

// PromptFacts are what a page fills a prompt with.
type PromptFacts struct {
	Findings []document.Finding `json:"findings"`

	// Diff is git's diff of what is to be committed.
	Diff string `json:"diff"`
}

// prompts are the prompts, in the order a page offers them.
var prompts = []Prompt{
	{
		Name:  "fix-problems",
		Title: "Fix this file's problems",
		Text: "Fix the problems of the attached file, and ask me which file if there is none. List them with judge_file, " +
			"change only what each one needs, and judge the file again before you finish.",
		Chip:         "file",
		Pages:        []string{"workbench"},
		ChangesFiles: true,
	},
	{
		Name:  "explain-file",
		Title: "Explain this file",
		Text: "Explain the attached file, and ask me which file if there is none. Go through what it defines one by one " +
			"and say what each does, in the game's own words. Look up each key you explain with lookup_definition.",
		Chip:  "file",
		Pages: []string{"workbench"},
	},
	{
		Name:  "explain-page",
		Title: "Explain this page",
		Text: "Explain the page of PMT I am looking at. Ask describe_view which page it is and what it shows, and read " +
			"what the page is for with read_guide and the topic pages. Then tell me in plain words what I see there and " +
			"what I can do with it.",
		Chip:  "page",
		Pages: []string{"home", "workbench", "almanac", "health", "patchcenter", "loadorder", "publish"},
	},
	{
		Name:  "localize",
		Title: "Write the missing localization",
		Text: "Write the localization the attached mod lacks, and ask me which mod if there is none. First find which " +
			"languages it has. For each but English, write_missing_texts adds the keys it lacks with their English text. " +
			"Translate those texts in the mod's own files, then judge the files.",
		Chip:         "mod",
		Pages:        []string{"workbench", "health"},
		ChangesFiles: true,
	},
	{
		Name:  "review-changes",
		Title: "Review my changes",
		Text: "Review the changes I have not committed yet: those of the attached mod, else those of every mod of mine in " +
			"the workspace. Read them with git status and git diff in the mod's folder, and judge each changed file with " +
			"judge_file. Tell me what is wrong and what could break in the game, the worst first, and change no file.",
		Chip:  "mod",
		Pages: []string{"workbench", "health"},
	},
	{
		Name:  "trace-event",
		Title: "Why does this event fire?",
		Text: "Why does the attached event fire? Ask me which event if there is none. Find what refers to it with " +
			"list_references, read what each place is written in, and follow those back the same way to what the game " +
			"fires by itself. Then tell me in plain words.",
		Chip:  "event",
		Pages: []string{"workbench", "almanac"},
	},
	{
		Name:  "fix-findings",
		Title: "Fix with an agent",
		Text: "Fix these problems, which PMT's checks found:\n\n{findings}\n\nChange only what each one needs, and judge " +
			"the files again with judge_file before you finish.",
		Pages:        []string{"workbench", "health"},
		ChangesFiles: true,
	},
	{
		Name:  "draft-commit-message",
		Title: "Draft the commit message",
		Text: "Write the git commit message for the staged diff below. Give a subject line of at most 72 characters, then, " +
			"only if the change needs explaining, a blank line and a short body. Answer with the message alone: no " +
			"quotes, no code block, no trailer such as Co-Authored-By, no other words. Use no tool.\n\n{diff}",
		Pages: []string{"workbench"},
	},
}

// ListPrompts returns the prompts, in the order a page offers them.
func (s *Service) ListPrompts() []Prompt { return slices.Clone(prompts) }

// BuildPrompt returns the text of the prompt with a name, filled with the facts it has a place for.
// A diff that is too long for a prompt is cut, and the text says so.
func (s *Service) BuildPrompt(name string, facts PromptFacts) (string, error) {
	const diffLimit = 60_000 // in bytes

	position := slices.IndexFunc(prompts, func(prompt Prompt) bool { return prompt.Name == name })
	if position < 0 {
		return "", fmt.Errorf("PMT has no prompt %q", name)
	}

	findings := make([]string, len(facts.Findings))
	for position, finding := range facts.Findings {
		findings[position] = "- " + describeFinding(finding, "")
	}

	diff := facts.Diff
	if len(diff) > diffLimit {
		end := diffLimit
		for !utf8.RuneStart(diff[end]) {
			end--
		}
		diff = diff[:end] + "\n\nThe diff goes on, and is cut here."
	}

	return strings.NewReplacer("{findings}", strings.Join(findings, "\n"), "{diff}", diff).Replace(prompts[position].Text), nil
}

// addPrompts gives a server the prompts that need no facts of a page.
func addPrompts(server *sdk.Server) {
	for _, prompt := range prompts {
		if prompt.Chip == "" {
			continue
		}

		described := &sdk.Prompt{Name: prompt.Name, Title: prompt.Title}
		server.AddPrompt(described, func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
			message := &sdk.PromptMessage{Role: "user", Content: &sdk.TextContent{Text: prompt.Text}}

			return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{message}}, nil
		})
	}
}
