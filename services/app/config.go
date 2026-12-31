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

	// Layouts holds a file for each workspace.
	Layouts string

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
	ID string `json:"id"`

	// Folder is saved as dir. Under another name, every recorded mod would lose its folder.
	Folder string `json:"dir"`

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

	// AgentFolder is the folder the workspace's agents start in. It is "" until the user picks one
	// or an agent first starts in a folder made for the workspace.
	AgentFolder string `json:"agentFolder"`

	AgentFolderColor string `json:"agentFolderColor"`

	// GameColor is a slot or a CSS color, or "" for the game's own.
	GameColor string `json:"gameColor"`

	HideChecklist bool `json:"hideChecklist"`

	// Settings are the workspace's own values, each of which stands over the app's.
	Settings map[string]string `json:"settings"`

	// IgnoredPairs are sorted pairs of mods whose conflicts are ignored.
	IgnoredPairs [][2]string `json:"ignoredPairs"`
}

// ScreenPlace is where an app window was left on the screens, in device-independent pixels.
type ScreenPlace struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`

	// Maximized leaves the four above as they were before.
	Maximized bool `json:"maximized"`

	// Open is true until the user closes the app window, which opens again with a workspace.
	Open bool `json:"open"`
}

// Config is the content of config.json.
type Config struct {
	Installs   []Install         `json:"installs"`
	Workspaces []Workspace       `json:"workspaces"`
	Settings   map[string]string `json:"settings"`

	// AppWindows has the last place of each row of the frontend's table of app windows.
	AppWindows map[string]ScreenPlace `json:"appWindows"`

	// Skipped is the release the user went back from, which update checks pass over.
	Skipped string `json:"skipped"`
}

// Setting is one row of the list of settings.
type Setting struct {
	// Key is written area.noun, such as code.minimap.
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`

	// Section is the page of Settings it stands on: general, appearance, code, keyboard or agents.
	Section string `json:"section"`

	Heading string `json:"heading"`

	// AppOnly means that no workspace may have a value of its own.
	AppOnly bool `json:"appOnly"`

	// Type picks the control: switch, choice, number, port, or one that few settings have.
	Type string `json:"type"`

	Default string `json:"default"`

	// Choices are none for a type whose choices the frontend has, as the themes and the pages.
	Choices []Choice `json:"choices,omitempty"`

	Min int `json:"min,omitempty"`
	Max int `json:"max,omitempty"`

	// Words are what else a search finds the setting by.
	Words string `json:"words"`
}

// Choice is one value a setting can have.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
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

// settings lists every setting, in the order Settings shows them.
var settings = []Setting{
	{Key: "appearance.simple", Label: "Simple interface",
		Section: "general", Heading: "New modders", Type: "switch", Default: "false",
		Description: "Hides Source control, Definitions, Git output, Terminal, the minimap, predicted text and " +
			"signature help, and keeps hover cards short. Off shows everything.",
		Words: "beginner novice minimal clutter hide advanced everything"},
	{Key: "guidance.newModders", Label: "Guidance for new modders",
		Section: "general", Heading: "New modders", Type: "switch", Default: "true",
		Description: "Shows How a mod works on Make a new mod and the first-mod checklist.",
		Words:       "tutorial onboarding beginner learn checklist"},
	{Key: "appearance.pages", Label: "Pages a workspace shows",
		Section: "general", Heading: "Opening a workspace", Type: "pages",
		Default:     "code,almanac,health,patch-center,publish",
		Description: "The pages the top bar shows, in order.",
		Words:       "sidebar navigation hide"},
	{Key: "general.opensOn", Label: "Page it opens on",
		Section: "general", Heading: "Opening a workspace", Type: "page", Default: "code",
		Description: "Where a workspace opens from the Library and the switcher.",
		Words:       "start home first page"},
	{Key: "general.reopenTabs", Label: "Reopen Code's tabs",
		Section: "general", Heading: "Opening a workspace", Type: "switch", Default: "true",
		Description: "Opens the tabs that were open when the workspace was last closed.",
		Words:       "files restore session"},
	{Key: "general.startPage", Label: "Open the start page",
		Section: "general", Heading: "Opening a workspace", Type: "switch", Default: "true",
		Description: "Opens it as a tab, in front of the reopened ones, each time the workspace opens. With no tab " +
			"open, the editor shows it either way.",
		Words: "welcome where you left off"},
	{Key: "general.errorMessages", Label: "Show a message when something in PMT fails",
		Section: "general", Heading: "Messages", Type: "switch", Default: "true",
		Description: "Shows a red message in the corner. Off, PMT only writes it to its log.",
		Words:       "errors toasts red notifications log"},

	{Key: "appearance.theme", Label: "Theme",
		Section: "appearance", Heading: "Colors", Type: "theme", Default: "pmt",
		Description: "Each theme comes dark and light and colors every page and the editor.",
		Words:       "colors palette skin match the workspace's game theme game colors"},
	{Key: "appearance.colorMode", Label: "Light or dark",
		Section: "appearance", Heading: "Colors", Type: "choice", Default: "dark",
		Choices: []Choice{
			{Value: "light", Label: "Light"},
			{Value: "dark", Label: "Dark"},
			{Value: "light-contrast", Label: "Light, high contrast"},
			{Value: "dark-contrast", Label: "Dark, high contrast"},
		},
		Description: "High contrast is any theme with stronger words and borders.",
		Words:       "light mode dark mode night accessibility"},
	{Key: "appearance.scale", Label: "Interface scale",
		Section: "appearance", Heading: "Size", Type: "choice", Default: "100",
		Choices: []Choice{
			{Value: "80", Label: "80%"},
			{Value: "90", Label: "90%"},
			{Value: "100", Label: "100%"},
			{Value: "110", Label: "110%"},
			{Value: "120", Label: "120%"},
			{Value: "130", Label: "130%"},
			{Value: "140", Label: "140%"},
			{Value: "150", Label: "150%"},
		},
		Description: "The size of the whole interface, as a percentage.",
		Words:       "zoom size percent"},
	{Key: "code.panelTextSize", Label: "Explorer and panel text size",
		Section: "appearance", Heading: "Size", Type: "number", Default: "13", Min: 10, Max: 20,
		Description: "The size of the text in the explorer and the panels in pixels.",
		Words:       "font sidebar"},
	{Key: "code.density", Label: "Row density",
		Section: "appearance", Heading: "Size", Type: "choice", Default: "default",
		Choices: []Choice{
			{Value: "compact", Label: "Compact"},
			{Value: "default", Label: "Default"},
			{Value: "relaxed", Label: "Relaxed"},
		},
		Description: "Compact fits more rows; relaxed is easier to hit.",
		Words:       "explorer tree rows spacing"},
	{Key: "code.font", Label: "Editor font",
		Section: "appearance", Heading: "The editor's text", Type: "font", Default: "Geist Mono",
		Description: "Any font installed on this computer, by name.",
		Words:       "typeface monospace"},
	{Key: "code.editorTextSize", Label: "Editor text size",
		Section: "appearance", Heading: "The editor's text", Type: "number", Default: "14", Min: 10, Max: 24,
		Description: "The size of the editor's text in pixels.",
		Words:       "font zoom"},
	{Key: "code.lineHeight", Label: "Line height",
		Section: "appearance", Heading: "The editor's text", Type: "choice", Default: "compact",
		Choices:     []Choice{{Value: "compact", Label: "Compact"}, {Value: "roomy", Label: "Roomy"}},
		Description: "The room between the editor's lines.",
		Words:       "spacing lines"},

	{Key: "code.indentWith", Label: "Indent with",
		Section: "code", Heading: "Typing", Type: "choice", Default: "tabs",
		Choices:     []Choice{{Value: "tabs", Label: "Tabs"}, {Value: "spaces", Label: "Spaces"}},
		Description: "What a new line is indented with where a file has no indentation of its own.",
		Words:       "tab spaces indent"},
	{Key: "code.indentation", Label: "Indent size",
		Section: "code", Heading: "Typing", Type: "number", Default: "4", Min: 1, Max: 8,
		Description: "The spaces an indent takes, and the width of a tab.",
		Words:       "tab spaces indent"},
	{Key: "code.closeBrackets", Label: "Close brackets and quotes",
		Section: "code", Heading: "Typing", Type: "switch", Default: "true",
		Description: "Typing { adds the }.",
		Words:       "braces pairs auto"},
	{Key: "code.complete", Label: "Completion list while typing",
		Section: "code", Heading: "Typing", Type: "switch", Default: "true",
		Description: "Shows the list of suggestions as you type. Off, only Ctrl Space opens it.",
		Words:       "autocomplete suggestions intellisense"},
	{Key: "code.completionPictures", Label: "Pictures in the completion list",
		Section: "code", Heading: "Typing", Type: "switch", Default: "true",
		Description: "Shows the picture of each image file beside the suggestions while you type a path.",
		Words:       "image texture dds icon preview thumbnail"},
	{Key: "code.predict", Label: "Predicted text",
		Section: "code", Heading: "Typing", Type: "switch", Default: "true",
		Description: "Shows the likeliest suggestion in grey ahead of the cursor. Tab takes it.",
		Words:       "inline ghost suggestion"},
	{Key: "code.signature", Label: "Signature help",
		Section: "code", Heading: "Typing", Type: "switch", Default: "true",
		Description: "Shows what an effect, scripted effect or scripted trigger takes while you fill in its arguments.",
		Words:       "parameters arguments"},
	{Key: "code.hover", Label: "Hover cards",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "Shows a card on the word under the pointer: what it is, where it is defined and its problems.",
		Words:       "tooltip documentation"},
	{Key: "code.textHints", Label: "Text after localization keys",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "Shows a localization key's text in grey after the key, in the workspace's language. A key no " +
			"language has text for shows no text yet.",
		Words: "localization loc yml inline hint preview"},
	{Key: "code.wordWrap", Label: "Word wrap",
		Section: "code", Heading: "Reading", Type: "switch", Default: "false",
		Description: "Long lines wrap at the editor's edge.",
		Words:       "lines wrapping"},
	{Key: "code.minimap", Label: "Minimap",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "The whole file in small at the editor's right edge.",
		Words:       "overview scroll"},
	{Key: "code.folding", Label: "Folding",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "A block's arrow in the gutter hides its lines.",
		Words:       "collapse fold gutter"},
	{Key: "code.indentGuides", Label: "Indent guides",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "A line down each block's indentation.",
		Words:       "indentation lines"},
	{Key: "code.bracketColors", Label: "Bracket pair colors",
		Section: "code", Heading: "Reading", Type: "switch", Default: "true",
		Description: "Each depth of { } in its own color.",
		Words:       "braces rainbow"},
	{Key: "code.whitespace", Label: "Show spaces and tabs",
		Section: "code", Heading: "Reading", Type: "switch", Default: "false",
		Description: "Draws every space and tab. Off draws only those in the selection.",
		Words:       "whitespace invisible characters"},
	{Key: "code.checks", Label: "Health checks",
		Section: "code", Heading: "Reading", Type: "checks", Default: "",
		Description: "The checks the editor shows. Turning one off hides it in the editor; Health still counts it.",
		Words:       "diagnostics problems lint ignore"},
	{Key: "code.gameFiles", Label: "Game files section",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "The game's files, read only, under the mods.",
		Words:       "explorer vanilla"},
	{Key: "code.hideBinaries", Label: "Hide binaries",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Leaves images, fonts and other files that are not text out of the explorer.",
		Words:       "explorer images fonts dds files"},
	{Key: "code.hideDotFolders", Label: "Hide dot folders",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "false",
		Description: "Leaves folders whose name starts with a dot, such as .workshop, out of the explorer. .git is " +
			"always left out.",
		Words: "explorer hidden dot folders workshop github"},
	{Key: "code.rootColors", Label: "Color each top folder",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "A mod's or the game's folder in its color, as well as its bar.",
		Words:       "explorer mod colors"},
	{Key: "code.stickyFolders", Label: "Sticky folders",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "A folder's name stays on top while you scroll its files.",
		Words:       "explorer scroll"},
	{Key: "code.followFile", Label: "Follow the open file",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "The explorer selects the file you switch to.",
		Words:       "explorer reveal select"},
	{Key: "code.wikiFollow", Label: "Wiki follows the open file",
		Section: "code", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Suggests pages for the file you are editing.",
		Words:       "wiki pages suggestions"},
	{Key: "visual.openVisual", Label: "Open drawable files in Visual",
		Section: "code", Heading: "Coats of arms", Type: "switch", Default: "false",
		Description: "A coat of arms file you open shows drawn, not as code.",
		Words:       "coat visual view code"},
	{Key: "terminal.shell", Label: "Default shell",
		Section: "code", Heading: "Terminal", Type: "shell", Default: "",
		Description: "The shell New shell starts; the arrow beside it starts another. Found by PMT unless you pick " +
			"one. On Windows: pwsh on the PATH, then PowerShell 7, then Windows PowerShell. On Linux: your $SHELL, " +
			"else sh.",
		Words: "terminal shell pwsh powershell bash zsh wsl program console default"},

	{Key: "shortcuts.bindings", Label: "Keyboard shortcuts",
		Section: "keyboard", AppOnly: true, Type: "shortcuts", Default: "",
		Description: "The shortcuts changed from PMT's own, by command.",
		Words:       "keys keybindings hotkeys rebind"},

	{Key: "agents.completion", Label: "Tab completion from GitHub Copilot",
		Section: "agents", AppOnly: true, Type: "switch", Default: "true",
		Description: "Suggests the next edit in the editor as you type, from GitHub Copilot's tab completion. It " +
			"runs once Copilot's tab completion is installed and you have signed in to it.",
		Words: "copilot autocomplete suggestions ghost text inline predict ai"},
	{Key: "agents.following", Label: "Show what each session follows",
		Section: "agents", AppOnly: true, Type: "switch", Default: "true",
		Description: "Opens each agent session with a folded line naming the instruction files and skills its agent " +
			"follows, and the folder it started in.",
		Words: "agents instructions skills agents.md claude.md files following"},
	{Key: "agents.allowed", Label: "Allowed without asking",
		Section: "agents", AppOnly: true, Type: "permissions", Default: "",
		Description: "The tools an agent may use without asking, after you chose Always allow for them. Each is the " +
			"agent and the tool, as the agent names it.",
		Words: "permissions always allow tools agents approve prompt"},
	{Key: "agents.shellAllowed", Label: "Shell commands allowed without asking",
		Section: "agents", AppOnly: true, Type: "permissions", Default: "",
		Description: "A shell command of Claude's that starts with one of these runs without asking you.",
		Words:       "permissions shell bash terminal command allow rules agents"},
	{Key: "agents.shellDenied", Label: "Shell commands refused",
		Section: "agents", AppOnly: true, Type: "permissions", Default: "",
		Description: "A shell command of Claude's that starts with one of these is refused without asking you.",
		Words:       "permissions shell bash terminal command deny refuse block rules agents"},
	{Key: "agents.port", Label: "Port",
		Section: "agents", AppOnly: true, Type: "port", Default: "47820", Min: 1024, Max: 65535,
		Description: "Fixed, so an agent registers PMT once. PMT's tools listen on 127.0.0.1 only. A new port takes " +
			"effect when PMT starts again, and each agent is registered again.",
		Words: "mcp agents server port claude copilot codex"},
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
	folders.Layouts = filepath.Join(folders.App, "layouts")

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
	if err := c.Write(change); err != nil {
		return err
	}

	application.Get().Event.Emit(EventConfigChanged, section)

	return nil
}

// Write is Update for a caller that emits EventConfigChanged itself, once what it holds of the
// config is up to date.
func (c *ConfigFile) Write(change func(config *Config) error) error {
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

	return nil
}

// LookupSetting returns a setting's value in a workspace: its own, else the app's, else the
// default. No workspace is "". It returns false if there is no such setting.
func (c *ConfigFile) LookupSetting(workspaceID, key string) (string, bool) {
	setting, ok := findSetting(key)
	if !ok {
		return "", false
	}

	return c.Config().readSetting(workspaceID, setting), true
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
	for _, record := range c.Workspaces {
		if value, ok := record.Settings[setting.Key]; ok && record.ID == workspaceID {
			return value
		}
	}

	if value, ok := c.Settings[setting.Key]; ok {
		return value
	}

	return setting.Default
}

func findSetting(key string) (Setting, bool) {
	position := slices.IndexFunc(settings, func(setting Setting) bool { return setting.Key == key })
	if position < 0 {
		return Setting{}, false
	}

	return settings[position], true
}
