package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/files"
)

// Folders are the folders PMT keeps its own files in.
type Folders struct {
	App   string
	Cache string
	Log   string

	// Trash holds deleted files until the next start empties it.
	Trash string
}

// Install is one game install PMT has recorded.
type Install struct {
	ID        string    `json:"id"`
	Game      string    `json:"game"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Version   string    `json:"version"`
	ScannedAt time.Time `json:"scannedAt"`
}

// Era is one era of a mod's calendar.
type Era struct {
	Name string `json:"name"`
	Year int    `json:"year"`
}

// Calendar is how a mod counts years and names months.
type Calendar struct {
	Eras []Era `json:"eras"`

	// Months are twelve names, or none for the game's own.
	Months []string `json:"months,omitempty"`
}

// Mod is one mod that a workspace records.
type Mod struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`

	// Color is an origin color slot o1 to o16, or a CSS color.
	Color string `json:"color"`

	Calendar Calendar `json:"calendar"`

	// WorkshopID is "" for an unpublished mod.
	WorkshopID string `json:"workshopId"`

	// LeftOut keeps the mod out of the compatibility checks.
	LeftOut bool `json:"leftOut"`

	// External is someone else's mod, which PMT never changes or publishes.
	External bool `json:"external"`

	// Base is the game version a patch's changes are counted from when the mod's descriptor gives
	// no readable supported version, or "" for none.
	Base string `json:"base"`
}

// Workspace is one recorded workspace: a game install and its mods.
type Workspace struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Install  string `json:"install"`
	Mods     []Mod  `json:"mods"`
	Language string `json:"language"`
	HomePage string `json:"homePage"`

	// AgentFolder is the folder the workspace's agents start in. It is "" until the user picks one
	// or an agent first starts in a folder made for the workspace.
	AgentFolder string `json:"agentFolder"`

	AgentFolderColor string `json:"agentFolderColor"`

	// GameColor is a slot or a CSS color, or "" for the game's own.
	GameColor string `json:"gameColor"`

	ResetTabs     bool              `json:"resetTabs"`
	HideChecklist bool              `json:"hideChecklist"`
	HideStartPage bool              `json:"hideStartPage"`
	Settings      map[string]string `json:"settings"`

	// IgnoredPairs are sorted pairs of mods whose conflicts are ignored.
	IgnoredPairs [][2]string `json:"ignoredPairs"`
}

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

	// Register is the command that registers PMT's tools with the agent outside PMT.
	Register string `json:"register,omitempty"`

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

// AgentFiles holds what each offered chat agent loads, by its id in the registry.
var AgentFiles = map[string]Loads{
	"claude-acp": {
		StartFiles:  [][]string{{"CLAUDE.md", "AGENTS.md"}, {"CLAUDE.local.md"}},
		ModFiles:    [][]string{{"CLAUDE.md"}},
		StartSkills: []string{".claude/skills", ".agents/skills"},
		ModSkills:   []string{".claude/skills", ".agents/skills"},
		Home:        ".claude/CLAUDE.md",
	},
	"github-copilot-cli": {
		StartFiles:  [][]string{{"AGENTS.md"}, {"CLAUDE.md"}, {"GEMINI.md"}, {".github/copilot-instructions.md"}},
		StartSkills: []string{".github/skills", ".agents/skills", ".claude/skills"},
		ModSkills:   []string{".agents/skills"},
		Home:        ".copilot/copilot-instructions.md",
	},
	"codex-acp": {
		StartFiles:  [][]string{{"AGENTS.override.md", "AGENTS.md"}},
		StartSkills: []string{".agents/skills"},
		ModSkills:   []string{".agents/skills"},
		Home:        ".codex/AGENTS.md",
	},
}

// ListAgentFiles returns the instruction files and skill folders the offered agents load, sorted.
func ListAgentFiles() []string {
	var paths []string
	for _, loads := range AgentFiles {
		for _, group := range slices.Concat(loads.StartFiles, loads.ModFiles) {
			paths = append(paths, group...)
		}

		paths = append(paths, slices.Concat(loads.StartSkills, loads.ModSkills)...)
	}

	slices.Sort(paths)

	return slices.Compact(paths)
}

// WindowSize records how the main app window was left.
type WindowSize struct {
	// Width and Height are in device-independent pixels, 0 before the first close.
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized"`
}

// Config is the content of config.json.
type Config struct {
	Installs   []Install         `json:"installs"`
	Workspaces []Workspace       `json:"workspaces"`
	Settings   map[string]string `json:"settings"`
	Window     WindowSize        `json:"window"`

	// Skipped is the release the user went back from, which update checks pass over.
	Skipped string `json:"skipped"`
}

// Setting is one row of the catalog of settings.
type Setting struct {
	// Key is written area.noun, such as code.minimap.
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help"`

	Section   string   `json:"section"`
	Workspace bool     `json:"workspace"`
	Type      string   `json:"type"`
	Default   string   `json:"default"`
	Choices   []string `json:"choices,omitempty"`
	Min       int      `json:"min,omitempty"`
	Max       int      `json:"max,omitempty"`
	Words     string   `json:"words"`
}

// ConfigFile is config.json held in memory for every service. It is safe for concurrent use.
type ConfigFile struct {
	Folders Folders
	path    string

	mu       sync.RWMutex
	config   Config
	revision int

	// readError is why config.json could not be read, or nil if it was. A config with a readError
	// is never written.
	readError error
}

// Catalog lists every setting.
var Catalog = []Setting{
	{Key: "appearance.simple", Label: "Simple interface",
		Section: "appearance", Type: "switch", Default: "false",
		Help: "Hides Source control, Entries, Git output, Terminal, the minimap, predicted text and signature help, and " +
			"keeps hover cards short. Off shows everything.",
		Words: "beginner novice minimal clutter hide advanced everything"},
	{Key: "appearance.theme", Label: "Theme",
		Section: "appearance", Type: "choice", Default: "pmt",
		Choices: []string{"pmt", "catppuccin", "one", "pierre", "jetbrains", "vscode", "ck3", "eu5", "vic3"},
		Help:    "Each theme comes dark and light and colors every page and the editor.",
		Words:   "colors palette skin"},
	{Key: "appearance.dark", Label: "Dark",
		Section: "appearance", Type: "switch", Default: "true",
		Help:  "Draws the theme in its dark colors rather than its light ones.",
		Words: "light mode night"},
	{Key: "appearance.matchGame", Label: "Match the workspace's game theme",
		Section: "appearance", Type: "switch", Default: "false",
		Help:  "Draws the app in the theme of the open workspace's game.",
		Words: "ck3 eu5 vic3 game colors"},
	{Key: "appearance.scale", Label: "Interface scale",
		Section: "appearance", Type: "number", Default: "100", Min: 80, Max: 150,
		Help:  "The size of the whole interface, as a percentage.",
		Words: "zoom size percent"},
	{Key: "appearance.pages", Label: "Pages a workspace shows",
		Section: "appearance", Type: "text", Default: "code,almanac,health,patch-center,publish",
		Help:  "The pages the top bar shows, in order.",
		Words: "sidebar navigation hide"},
	{Key: "guidance.newModders", Label: "Guidance for new modders",
		Section: "guidance", Type: "switch", Default: "true",
		Help:  "Shows How a mod works on Make a new mod and the first-mod checklist.",
		Words: "tutorial onboarding beginner learn checklist"},
	{Key: "terminal.shell", Label: "Default shell",
		Section: "terminal", Type: "text", Default: "",
		Help: "The shell New shell starts; the arrow beside it starts another. Found by PMT unless you pick one. On " +
			"Windows: pwsh on the PATH, then PowerShell 7, then Windows PowerShell. On Linux: your $SHELL, else sh.",
		Words: "terminal shell pwsh powershell bash zsh wsl program console default"},
	{Key: "agents.port", Label: "Port",
		Section: "agents", Type: "port", Default: "47820", Min: 1024, Max: 65535,
		Help: "Fixed, so an agent registers PMT once. PMT's tools listen on 127.0.0.1 only. A new port takes " +
			"effect when PMT starts again, and each agent is registered again.",
		Words: "mcp agents server port claude copilot codex"},
	{Key: "agents.completion", Label: "Tab completion from GitHub Copilot",
		Section: "agents", Type: "switch", Default: "true",
		Help: "Suggests the next edit in the editor as you type, from GitHub Copilot's tab completion. It runs once " +
			"Copilot's tab completion is installed above and you have signed in to it.",
		Words: "copilot autocomplete suggestions ghost text inline predict ai"},
	{Key: "agents.following", Label: "Show what each session follows",
		Section: "agents", Type: "switch", Default: "true",
		Help: "Opens each agent session with a folded line naming the instruction files and skills its agent " +
			"follows, and the folder it started in.",
		Words: "agents instructions skills agents.md claude.md files following"},
	{Key: "agents.allowed", Label: "Allowed without asking",
		Section: "agents", Type: "text", Default: "",
		Help: "The tools an agent may use without asking, after you chose Always allow for them. Each is the agent and " +
			"the tool, as the agent names it.",
		Words: "permissions always allow tools agents approve prompt"},
	{Key: "agents.shellAllowed", Label: "Shell commands allowed without asking",
		Section: "agents", Type: "text", Default: "",
		Help:  "A shell command of Claude's that starts with one of these runs without asking you.",
		Words: "permissions shell bash terminal command allow rules agents"},
	{Key: "agents.shellDenied", Label: "Shell commands refused",
		Section: "agents", Type: "text", Default: "",
		Help:  "A shell command of Claude's that starts with one of these is refused without asking you.",
		Words: "permissions shell bash terminal command deny refuse block rules agents"},
	{Key: "shortcuts.bindings", Label: "Keyboard shortcuts",
		Section: "shortcuts", Type: "text", Default: "",
		Help:  "The shortcuts changed from PMT's own, by command.",
		Words: "keys keybindings hotkeys rebind"},
	{Key: "code.editorTextSize", Label: "Editor text size",
		Section: "editor", Type: "number", Default: "14", Min: 10, Max: 24,
		Help:  "The size of the editor's text in pixels.",
		Words: "font zoom"},
	{Key: "code.panelTextSize", Label: "Explorer and panel text size",
		Section: "explorer", Type: "number", Default: "13", Min: 10, Max: 20,
		Help:  "The size of the text in the explorer and the panels in pixels.",
		Words: "font sidebar"},
	{Key: "code.font", Label: "Editor font",
		Section: "editor", Type: "text", Default: "Geist Mono",
		Help:  "Any font installed on this computer, by name.",
		Words: "typeface monospace"},
	{Key: "code.lineHeight", Label: "Line height",
		Section: "editor", Type: "choice", Default: "compact", Choices: []string{"compact", "roomy"},
		Help:  "The room between the editor's lines.",
		Words: "spacing lines"},
	{Key: "code.density", Label: "Row density",
		Section: "explorer", Type: "choice", Default: "default", Choices: []string{"compact", "default", "relaxed"},
		Help:  "Compact fits more rows; relaxed is easier to hit.",
		Words: "explorer tree rows spacing"},
	{Key: "code.indentWith", Label: "Indent with",
		Section: "editor", Type: "choice", Default: "tabs", Choices: []string{"tabs", "spaces"},
		Help:  "What a new line is indented with where a file has no indentation of its own.",
		Words: "tab spaces indent"},
	{Key: "code.indentation", Label: "Indent size",
		Section: "editor", Type: "number", Default: "4", Min: 1, Max: 8,
		Help:  "The spaces an indent takes, and the width of a tab.",
		Words: "tab spaces indent"},
	{Key: "code.checks", Label: "Health checks",
		Section: "checks", Workspace: true, Type: "text", Default: "",
		Help:  "The checks the editor shows. Turning one off hides it in the editor; Health still counts it.",
		Words: "diagnostics problems lint ignore"},
	{Key: "code.wordWrap", Label: "Word wrap",
		Section: "editor", Type: "switch", Default: "false",
		Help:  "Long lines wrap at the editor's edge.",
		Words: "lines wrapping"},
	{Key: "code.closeBrackets", Label: "Close brackets and quotes",
		Section: "editor", Type: "switch", Default: "true",
		Help:  "Typing { adds the }.",
		Words: "braces pairs auto"},
	{Key: "code.minimap", Label: "Minimap",
		Section: "editor", Type: "switch", Default: "true",
		Help:  "The whole file in small at the editor's right edge.",
		Words: "overview scroll"},
	{Key: "code.indentGuides", Label: "Indent guides",
		Section: "editor", Type: "switch", Default: "true",
		Help:  "A line down each block's indentation.",
		Words: "indentation lines"},
	{Key: "code.bracketColors", Label: "Bracket pair colors",
		Section: "editor", Type: "switch", Default: "true",
		Help:  "Each depth of { } in its own color.",
		Words: "braces rainbow"},
	{Key: "code.whitespace", Label: "Show spaces and tabs",
		Section: "editor", Type: "switch", Default: "false",
		Help:  "Draws every space and tab. Off draws only those in the selection.",
		Words: "whitespace invisible characters"},
	{Key: "code.folding", Label: "Folding",
		Section: "editor", Type: "switch", Default: "true",
		Help:  "A block's arrow in the gutter hides its lines.",
		Words: "collapse fold gutter"},
	{Key: "code.hover", Label: "Hover cards",
		Section: "language", Type: "switch", Default: "true",
		Help:  "Shows a card on the word under the pointer: what it is, where it is defined and its problems.",
		Words: "tooltip documentation"},
	{Key: "code.complete", Label: "Completion list while typing",
		Section: "language", Type: "switch", Default: "true",
		Help:  "Shows the list of suggestions as you type. Off, only Ctrl Space opens it.",
		Words: "autocomplete suggestions intellisense"},
	{Key: "code.predict", Label: "Predicted text",
		Section: "language", Type: "switch", Default: "true",
		Help:  "Shows the likeliest suggestion in grey ahead of the cursor. Tab takes it.",
		Words: "inline ghost suggestion"},
	{Key: "code.signature", Label: "Signature help",
		Section: "language", Type: "switch", Default: "true",
		Help:  "Shows what an effect or scripted macro takes while you fill in its arguments.",
		Words: "parameters arguments"},
	{Key: "code.textHints", Label: "Text after localization keys",
		Section: "language", Type: "switch", Default: "true",
		Help: "Shows a localization key's text in grey after the key, in the workspace's language. A key no language " +
			"has text for shows no text yet.",
		Words: "localization loc yml inline hint preview"},
	{Key: "code.completionPictures", Label: "Pictures in the completion list",
		Section: "language", Type: "switch", Default: "true",
		Help:  "Shows the picture of each image file beside the suggestions while you type a path.",
		Words: "image texture dds icon preview thumbnail"},
	{Key: "code.stickyFolders", Label: "Sticky folders",
		Section: "explorer", Type: "switch", Default: "true",
		Help:  "A folder's name stays on top while you scroll its files.",
		Words: "explorer scroll"},
	{Key: "code.gameFiles", Label: "Game files section",
		Section: "explorer", Type: "switch", Default: "true",
		Help:  "The game's files, read only, under the mods.",
		Words: "explorer vanilla"},
	{Key: "code.hideBinaries", Label: "Hide binaries",
		Section: "explorer", Type: "switch", Default: "true",
		Help:  "Leaves images, fonts and other files that are not text out of the explorer.",
		Words: "explorer images fonts dds files"},
	{Key: "code.hideDotFolders", Label: "Hide dot folders",
		Section: "explorer", Type: "switch", Default: "false",
		Help:  "Leaves folders whose name starts with a dot, such as .workshop, out of the explorer. .git is always left out.",
		Words: "explorer hidden dot folders workshop github"},
	{Key: "code.rootColors", Label: "Color each top folder",
		Section: "explorer", Type: "switch", Default: "true",
		Help:  "A mod's or the game's folder in its color, as well as its bar.",
		Words: "explorer mod colors"},
	{Key: "code.followFile", Label: "Follow the open file",
		Section: "explorer", Type: "switch", Default: "true",
		Help:  "The explorer selects the file you switch to.",
		Words: "explorer reveal select"},
	{Key: "code.wikiFollow", Label: "Wiki follows the open file",
		Section: "wiki", Type: "switch", Default: "true",
		Help:  "Suggests pages for the file you are editing.",
		Words: "wiki pages suggestions"},
	{Key: "visual.openVisual", Label: "Open drawable files in Visual",
		Section: "visual", Type: "switch", Default: "false",
		Help:  "A coat of arms file you open shows drawn, not as code.",
		Words: "coat visual view code"},
}

// ResolveFolders finds PMT's folders and makes those that are missing, except the trash.
func ResolveFolders() (Folders, error) {
	const folder = "paradox-modding-tools"

	config, err := os.UserConfigDir()
	if err != nil {
		return Folders{}, err
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return Folders{}, err
	}

	// The log stays open while the app runs, so it sits outside the cache a reset empties.
	folders := Folders{App: filepath.Join(config, folder), Log: filepath.Join(cache, folder)}
	folders.Cache = filepath.Join(folders.Log, "cache")
	folders.Trash = filepath.Join(folders.Cache, "trash")

	for _, dir := range []string{folders.App, folders.Cache, folders.Log} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Folders{}, err
		}
	}

	return folders, nil
}

// ReadJSON reads a JSON file into a value. A missing file returns the zero value and no error.
func ReadJSON[T any](path string) (T, error) {
	var value, zero T

	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return zero, nil
	}

	if err != nil {
		return zero, err
	}

	if err := json.Unmarshal(content, &value); err != nil {
		return zero, fmt.Errorf("%s: %w", path, err)
	}

	return value, nil
}

// WriteJSON writes a value as indented JSON atomically.
func WriteJSON(path string, value any) error {
	content, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	return files.WriteAtomic(path, append(content, '\n'))
}

func openConfig(folders Folders) *ConfigFile {
	file := &ConfigFile{Folders: folders, path: filepath.Join(folders.App, "config.json")}
	file.config, file.readError = ReadJSON[Config](file.path)

	return file
}

// Config returns the config as held. Its slices and maps are shared, so the caller must not mutate
// them.
func (c *ConfigFile) Config() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.config
}

// Revision returns how many times Update has changed the config.
func (c *ConfigFile) Revision() int {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.revision
}

// Update runs a change on a copy of the config, writes it and emits EventConfigChanged with the
// section ("" for all).
func (c *ConfigFile) Update(section string, change func(config *Config) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.readError != nil {
		return errors.New("config.json could not be read when the app started, so it is not written")
	}

	content, err := json.Marshal(c.config)
	if err != nil {
		return err
	}

	var next Config
	if err := json.Unmarshal(content, &next); err != nil {
		return err
	}

	if err := change(&next); err != nil {
		return err
	}

	if err := WriteJSON(c.path, next); err != nil {
		return err
	}

	c.config = next
	c.revision++
	application.Get().Event.Emit(EventConfigChanged, section)

	return nil
}

// LookupSetting returns a setting's value in a workspace, or the catalog's default. It returns
// false if the catalog has no such setting.
func (c *ConfigFile) LookupSetting(workspaceID, key string) (string, bool) {
	row := slices.IndexFunc(Catalog, func(setting Setting) bool { return setting.Key == key })
	if row < 0 {
		return "", false
	}

	return c.Config().readSetting(workspaceID, Catalog[row]), true
}

// ListSetting returns the comma-separated parts of a list setting, omitting blank parts.
func (c *ConfigFile) ListSetting(workspaceID, key string) []string {
	value, _ := c.LookupSetting(workspaceID, key)

	var parts []string
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}

	return parts
}

func (c Config) readSetting(workspaceID string, setting Setting) string {
	values := c.Settings
	if setting.Workspace {
		values = nil
		position := slices.IndexFunc(c.Workspaces, func(record Workspace) bool {
			return record.ID == workspaceID
		})
		if position >= 0 {
			values = c.Workspaces[position].Settings
		}
	}

	if value, ok := values[setting.Key]; ok {
		return value
	}

	return setting.Default
}
