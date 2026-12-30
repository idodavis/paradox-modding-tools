package app

import (
	"os"
	"slices"

	"paradox-modding-tools/internal/files"
)

// Skeleton is the initial text of one kind of instruction file PMT makes for an agent in the
// agent folder: a skill, a command or a subagent.
type Skeleton struct {
	Label string `json:"label"`

	// Path is the file's path under the agent folder, and Text is what the new file holds. Each
	// has %s where the name the user gives goes.
	Path string `json:"path"`
	Text string `json:"text"`

	// InMods reports whether a mod's folder may hold the file too.
	InMods bool `json:"inMods,omitempty"`
}

// Agent is one coding agent PMT can start for a chat or tab completion.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	Program string   `json:"program,omitempty"`
	Args    []string `json:"args,omitempty"`

	// Register is the command that registers PMT's tools with the agent outside PMT, and
	// RegisterNote is an optional comment line shown above it.
	Register     string `json:"register,omitempty"`
	RegisterNote string `json:"registerNote,omitempty"`

	Skeletons  []Skeleton `json:"skeletons,omitempty"`
	Guards     bool       `json:"guards,omitempty"`
	ShellRules bool       `json:"shellRules,omitempty"`

	// FolderArg is the argument before each additional allowed folder, and DenyArg is the argument
	// refusing edits in a folder (%s for the folder).
	FolderArg string `json:"-"`
	DenyArg   string `json:"-"`

	Steers          bool     `json:"steers,omitempty"`
	StartMode       string   `json:"startMode,omitempty"`
	Bypasses        []string `json:"bypasses,omitempty"`
	HomePlanFolder  string   `json:"homePlanFolder,omitempty"`
	MissingFeatures []string `json:"missingFeatures,omitempty"`
	Chat            string   `json:"chat,omitempty"`
	Completion      bool     `json:"completion,omitempty"`
	Package         string   `json:"-"`
	Script          string   `json:"-"`
	Env             []string `json:"-"`
	Loads           Loads    `json:"-"`
}

// Loads lists the instruction files and skill folders one coding agent loads by itself.
type Loads struct {
	StartFiles, ModFiles   [][]string
	StartSkills, ModSkills []string

	// Home is its own instruction file under the user's home folder.
	Home string
}

// ResolveHome returns the path of the agent's own instruction file in the user's home folder.
func (l Loads) ResolveHome() string {
	home, _ := os.UserHomeDir()

	return files.Join(home, l.Home)
}

var skillSkeleton = Skeleton{
	Label:  "skill",
	Path:   ".agents/skills/%s/SKILL.md",
	Text:   "---\nname: %s\ndescription: \n---\n\n",
	InMods: true,
}

// Agents lists every coding agent and completion server PMT offers, with its launch settings,
// registration text and instruction files.
var Agents = []Agent{
	{
		ID:         "claude-acp",
		Name:       "Claude",
		Guards:     true,
		ShellRules: true,
		Steers:     true,
		Bypasses:   []string{"bypassPermissions"},
		Register:   `claude mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
		Skeletons: []Skeleton{
			skillSkeleton,
			{
				Label: "command",
				Path:  ".claude/commands/%s.md",
				Text:  "---\ndescription: \n---\n\n",
			},
			{
				Label: "subagent",
				Path:  ".claude/agents/%s.md",
				Text:  "---\nname: %s\ndescription: \n---\n\n",
			},
		},
		Loads: Loads{
			StartFiles:  [][]string{{"CLAUDE.md", "AGENTS.md"}, {"CLAUDE.local.md"}},
			ModFiles:    [][]string{{"CLAUDE.md"}},
			StartSkills: []string{".claude/skills", ".agents/skills"},
			ModSkills:   []string{".claude/skills", ".agents/skills"},
			Home:        ".claude/CLAUDE.md",
		},
	},
	{
		ID:              "github-copilot-cli",
		Name:            "GitHub Copilot",
		Guards:          true,
		Args:            []string{"--allow-all-mcp-server-instructions"},
		FolderArg:       "--add-dir",
		DenyArg:         "--deny-tool=write(%s/**)",
		Env:             []string{"COPILOT_SKILLS_DIRS={skills}"},
		Register:        `copilot mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
		Skeletons:       []Skeleton{skillSkeleton},
		MissingFeatures: []string{"subagents", "background commands", "copies of a session", "session titles"},
		Bypasses: []string{
			"https://agentclientprotocol.com/protocol/session-modes#autopilot",
			"allow_all=on",
		},
		HomePlanFolder: ".copilot/session-state",
		Loads: Loads{
			StartFiles:  [][]string{{"AGENTS.md"}, {"CLAUDE.md"}, {"GEMINI.md"}, {".github/copilot-instructions.md"}},
			StartSkills: []string{".github/skills", ".agents/skills", ".claude/skills"},
			ModSkills:   []string{".agents/skills"},
			Home:        ".copilot/copilot-instructions.md",
		},
	},
	{
		ID:         "copilot-language-server",
		Name:       "GitHub Copilot",
		Chat:       "github-copilot-cli",
		Completion: true,
		Package:    "@github/copilot-language-server",
		Script:     "dist/language-server.js",
		Args:       []string{"--acp"},
		Env:        []string{"GITHUB_COPILOT_ACP_USE_CLI=0"},
	},
	{
		ID:              "codex-acp",
		Name:            "Codex",
		Steers:          true,
		StartMode:       "workspace-write",
		Bypasses:        []string{"agent", "agent-full-access"},
		Register:        "[mcp_servers.pmt]\nurl = \"{url}\"\nhttp_headers = { Authorization = \"Bearer {token}\" }",
		RegisterNote:    "# add to ~/.codex/config.toml",
		Skeletons:       []Skeleton{skillSkeleton},
		MissingFeatures: []string{"background commands"},
		Loads: Loads{
			StartFiles:  [][]string{{"AGENTS.override.md", "AGENTS.md"}},
			StartSkills: []string{".agents/skills"},
			ModSkills:   []string{".agents/skills"},
			Home:        ".codex/AGENTS.md",
		},
	},
}

// ListAgentFiles returns the instruction files and skill folders the offered agents load, sorted.
func ListAgentFiles() []string {
	var paths []string
	for _, agent := range Agents {
		for _, group := range slices.Concat(agent.Loads.StartFiles, agent.Loads.ModFiles) {
			paths = append(paths, group...)
		}

		paths = append(paths, slices.Concat(agent.Loads.StartSkills, agent.Loads.ModSkills)...)
	}

	slices.Sort(paths)

	return slices.Compact(paths)
}
