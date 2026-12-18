package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
)

// An OfferedAgent is an agent as PMT offers it, on any computer. Its texts that are no words for
// the user may hold the placeholders of placeholderValues.
type OfferedAgent struct {
	ID   string `json:"id"` // the one the registry of the Agent Client Protocol has for it
	Name string `json:"name"`

	// NeedsNode is whether npm installs it and Node runs it.
	NeedsNode bool `json:"needsNode"`

	// HasFolderRules is whether it takes rules that keep it off the folders nothing may change, and
	// HasShellRules whether it takes the user's own rules for shell commands.
	HasFolderRules bool `json:"hasFolderRules"`
	HasShellRules  bool `json:"hasShellRules"`

	// TakesPromptsInTurn is whether a prompt sent while it works goes into that turn.
	TakesPromptsInTurn bool `json:"takesPromptsInTurn"`

	// FirstMode is the mode its sessions begin in, and "" for the agent's own pick. AsksNothingIn
	// are the modes and options in which it asks PMT nothing before it acts.
	FirstMode     string   `json:"firstMode"`
	AsksNothingIn []string `json:"asksNothingIn"`

	// Missing are the features it does not have, in words.
	Missing []string `json:"missing"`

	// CompletesFor is the id of the agent whose tab completion this one answers, and "" for an
	// agent the user talks to.
	CompletesFor string `json:"completesFor"`

	NewFiles []NewAgentFile `json:"newFiles"`

	userProgram userProgram

	// npmPackage and script are of an agent the registry does not have: its package, and the path
	// in it of the script that starts it.
	npmPackage, script string

	// arguments and variables are what it is started with. helpArguments are given only to a
	// version whose help names them.
	arguments, helpArguments []string
	variables                map[string]string

	// session is what each session is given in the protocol's field for an agent's own settings,
	// and settingsFiles the JSON files written before it starts, by their relative path from the
	// folder it starts in.
	session       map[string]any
	settingsFiles map[string]any

	planFolders []string

	// Its rules write a drive as a folder of its letter where hasDriveFolders is set, and each text
	// of pathReplacements as another.
	hasDriveFolders  bool
	pathReplacements map[string]string

	// inAgentFolder and inMods are what it loads by itself in the agent folder, and in a mod's.
	inAgentFolder, inMods loads

	// homeFile is its own instruction file, from the user's home. isHomeFileAsked is whether PMT
	// must ask it to read that one.
	homeFile        string
	isHomeFileAsked bool

	// deletion is nil for an agent that deletes its sessions by the protocol.
	deletion *sessionDeletion

	// registration is the text that gives PMT's tools to the agent where it runs outside PMT.
	registration string
}

// A NewAgentFile is a file of its own that an agent reads and PMT can make. A name the user gives
// stands at %s in its path and its text.
type NewAgentFile struct {
	Label string `json:"label"`
	Path  string `json:"path"`

	// InMods is whether an agent reads it from a mod's folder too.
	InMods bool `json:"inMods"`

	text string
}

// A userProgram is the agent as the user may have installed it: its name, and the folders of their
// home it may be in. An agent that runs on Node is pointed at it by a variable, and any other is
// that program itself. The zero userProgram is of an agent PMT always installs itself.
type userProgram struct {
	name        string
	homeFolders []string
	variable    string
}

// loads are the instruction files an agent loads in a folder, and its folders of skills. Of each
// group of files it loads the first that is there.
type loads struct {
	files  [][]string
	skills []string
}

// A sessionDeletion is how an agent's own program deletes a session.
type sessionDeletion struct {
	arguments []string
	variables map[string]string
}

// newSkill is the skill that every agent loads.
var newSkill = NewAgentFile{
	Label: "skill", Path: sharedSkills + "/%s/SKILL.md", InMods: true, text: "---\nname: %s\ndescription: \n---\n\n",
}

// offeredAgents are the agents PMT offers, in the order Settings lists them. What each loads, takes
// and lacks was measured with the agent itself. Its package, its version and what else it is
// started with come from the registry of the Agent Client Protocol.
var offeredAgents = []OfferedAgent{
	{
		ID:                 "claude-acp",
		Name:               "Claude",
		NeedsNode:          true,
		HasFolderRules:     true,
		HasShellRules:      true,
		TakesPromptsInTurn: true,
		AsksNothingIn:      []string{"bypassPermissions"}, // its deny rules still hold in it
		NewFiles: []NewAgentFile{
			newSkill,
			{Label: "command", Path: ".claude/commands/%s.md", text: "---\ndescription: \n---\n\n"},
			{Label: "subagent", Path: ".claude/agents/%s.md", text: "---\nname: %s\ndescription: \n---\n\n"},
		},
		// The adapter starts Claude Code, its own copy or the one this variable names.
		userProgram: userProgram{
			name: "claude", homeFolders: []string{".local/bin"}, variable: "CLAUDE_CODE_EXECUTABLE",
		},
		session: map[string]any{"claudeCode": map[string]any{"options": map[string]any{
			"settings": map[string]any{
				"permissions": map[string]any{
					"allow": []any{"Bash({allowed}:*)"},
					// A path from the top of the disk has two slashes.
					"deny": []any{"Edit(/{read_only}/**)", "Bash({denied}:*)"},
				},
				"plansDirectory": "plans",
			},
			// Without this it loads no CLAUDE.md of a mod.
			"env": map[string]any{"CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD": "1"},
			// It loads the skills of .agents only as a plugin.
			"plugins": []any{map[string]any{"type": "local", "path": "{folders/.agents}"}},
		}}},
		planFolders:     []string{"{agent_folder/plans}"},
		hasDriveFolders: true,
		inAgentFolder: loads{
			files:  [][]string{{"CLAUDE.md", "AGENTS.md"}, {"CLAUDE.local.md"}},
			skills: []string{".claude/skills", sharedSkills},
		},
		inMods:       loads{files: [][]string{{"CLAUDE.md"}}, skills: []string{".claude/skills", sharedSkills}},
		homeFile:     ".claude/CLAUDE.md",
		registration: `claude mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
	},
	{
		ID:                 "codex-acp",
		Name:               "Codex",
		NeedsNode:          true,
		TakesPromptsInTurn: true,
		FirstMode:          "workspace-write", // in its other two a reviewer of its own answers for the user
		AsksNothingIn:      []string{"agent", "agent-full-access"},
		Missing:            []string{"background commands"},
		NewFiles:           []NewAgentFile{newSkill},
		userProgram: userProgram{
			name:        "codex",
			homeFolders: []string{"AppData/Local/Programs/OpenAI/Codex/bin", ".local/bin"},
			variable:    "CODEX_PATH",
		},
		inAgentFolder: loads{files: [][]string{{"AGENTS.override.md", "AGENTS.md"}}, skills: []string{sharedSkills}},
		inMods:        loads{skills: []string{sharedSkills}},
		homeFile:      ".codex/AGENTS.md",
		registration: `[mcp_servers.pmt]
url = "{url}"
http_headers = { Authorization = "Bearer {token}" }`,
	},
	{
		ID:             "github-copilot-cli",
		Name:           "GitHub Copilot",
		NeedsNode:      true,
		HasFolderRules: true,
		AsksNothingIn: []string{
			"https://agentclientprotocol.com/protocol/session-modes#autopilot", "allow_all=on",
			"allow_all=auto", // a reviewer of its own answers for the user
		},
		Missing:  []string{"subagents", "background commands", "copies of a session", "session titles"},
		NewFiles: []NewAgentFile{newSkill},
		arguments: []string{
			"--allow-all-mcp-server-instructions", // without it, it is never shown PMT's instructions
			"--add-dir={mods}",
			"--deny-tool=write({read_only}/**)",
		},
		variables:   map[string]string{"COPILOT_SKILLS_DIRS": "{mods/.agents/skills}"},
		planFolders: []string{"{home/.copilot/session-state}"},
		// A rule ends at a closing parenthesis, so those of a path are written as any one character.
		pathReplacements: map[string]string{"(": "?", ")": "?"},
		inAgentFolder: loads{
			files:  [][]string{{"AGENTS.md"}, {"CLAUDE.md"}, {"GEMINI.md"}, {".github/copilot-instructions.md"}},
			skills: []string{".github/skills", sharedSkills, ".claude/skills"},
		},
		inMods:       loads{skills: []string{sharedSkills}},
		homeFile:     ".copilot/copilot-instructions.md",
		registration: `copilot mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
	},
	{
		ID:           "copilot-language-server",
		Name:         "GitHub Copilot",
		NeedsNode:    true,
		CompletesFor: "github-copilot-cli",
		npmPackage:   "@github/copilot-language-server",
		script:       "dist/language-server.js",
		arguments:    []string{"--acp"},
		// It answers by itself, with the program above kept out of it.
		variables: map[string]string{"GITHUB_COPILOT_ACP_USE_CLI": "0"},
	},
	{
		ID:             "antigravity-acp",
		Name:           "Google Antigravity",
		HasFolderRules: true,
		HasShellRules:  true,
		NewFiles:       []NewAgentFile{newSkill},
		userProgram:    userProgram{name: "agy", homeFolders: []string{"AppData/Local/agy/bin", ".local/bin"}},
		// Its help names this argument and its website does not, so a version without it must start
		// too. Its own delete wants a folder named .gemini.
		helpArguments: []string{"--gemini-dir={agent_folder/.antigravity/.gemini}"},
		settingsFiles: map[string]any{
			".antigravity/.gemini/antigravity-cli/settings.json": map[string]any{"permissions": map[string]any{
				"allow": []any{"command(regex:{allowed_regexp})"},
				"deny":  []any{"write_file({read_only})", "command(regex:{denied_regexp})"},
			}},
			// It finds no skill of .claude by itself, and none of the user's own from a folder
			// PMT gives it.
			".antigravity/.gemini/config/skills.json": map[string]any{"entries": []any{
				map[string]any{"path": "{folders/.claude/skills}"}, map[string]any{"path": "~/.agents/skills"},
			}},
		},
		planFolders: []string{"{agent_folder/.antigravity/.gemini/antigravity-cli/brain}"},
		inAgentFolder: loads{
			files:  [][]string{{"AGENTS.md"}, {"GEMINI.md"}, {".agents/rules/*.md"}},
			skills: []string{sharedSkills, ".claude/skills"},
		},
		inMods: loads{
			files:  [][]string{{"AGENTS.md"}, {"GEMINI.md"}, {".agents/rules/*.md"}},
			skills: []string{sharedSkills, ".claude/skills"},
		},
		homeFile:        ".gemini/GEMINI.md",
		isHomeFileAsked: true, // it loads that only from its usual folder, and PMT gives it another
		deletion: &sessionDeletion{
			arguments: []string{"conversations", "clean", "--yes", "{session}"},
			variables: map[string]string{
				"HOME": "{agent_folder/.antigravity}", "USERPROFILE": "{agent_folder/.antigravity}",
			},
		},
		registration: `agy mcp add --header "Authorization: Bearer {token}" pmt {url}`,
	},
}

// lookupOffered returns the agent with an id, and an error where PMT offers none.
func lookupOffered(id string) (*OfferedAgent, error) {
	position := slices.IndexFunc(offeredAgents, func(agent OfferedAgent) bool { return agent.ID == id })
	if position < 0 {
		return nil, fmt.Errorf("PMT offers no agent %q", id)
	}

	return &offeredAgents[position], nil
}

// listSessionAgents returns the agents the user talks to.
func listSessionAgents() []OfferedAgent {
	return slices.DeleteFunc(slices.Clone(offeredAgents), func(agent OfferedAgent) bool {
		return agent.CompletesFor != ""
	})
}

// ListHomePaths returns the path of each agent's own instruction file in the user's home, which is
// the user's to change though it is in no workspace.
func ListHomePaths() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	var paths []string
	for _, agent := range listSessionAgents() {
		paths = append(paths, files.Join(home, agent.homeFile))
	}

	return paths
}

// A Registration is the text that gives PMT's tools to an agent the user runs outside PMT: a
// command, or lines of the agent's own settings.
type Registration struct {
	AgentID string `json:"agentId"`
	Name    string `json:"name"`
	Text    string `json:"text"`
}

// ListRegistrations returns the Registration of each agent, given the address and the token of the
// server of PMT's tools.
func ListRegistrations(url, token string) []Registration {
	values := placeholderValues{texts: map[string]string{"url": url, "token": token}}

	var registrations []Registration
	for _, agent := range listSessionAgents() {
		registrations = append(registrations, Registration{
			AgentID: agent.ID, Name: agent.Name, Text: values.fillText(agent.registration),
		})
	}

	return registrations
}

// findUserProgram returns the path of an agent's program where the user has one.
func findUserProgram(agent *OfferedAgent) (string, bool) {
	if agent.userProgram.name == "" {
		return "", false
	}

	return program.Find(agent.userProgram.name, agent.userProgram.homeFolders)
}

// toRulePath returns a path as an agent's rules write it, always with forward slashes.
func toRulePath(agent *OfferedAgent, path string) string {
	drive := filepath.VolumeName(path)
	path = filepath.ToSlash(path)
	if agent.hasDriveFolders && strings.HasSuffix(drive, ":") {
		path = "/" + strings.ToLower(strings.TrimSuffix(drive, ":")) + strings.TrimPrefix(path, drive)
	}
	for text, replacement := range agent.pathReplacements {
		path = strings.ReplaceAll(path, text, replacement)
	}

	return path
}
