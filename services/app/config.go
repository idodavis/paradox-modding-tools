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

// Folders are the folders PMT keeps its own files in, and the user's Documents.
type Folders struct {
	App       string
	Cache     string
	Log       string
	Documents string

	// Layouts holds a file for each workspace.
	Layouts string

	// Trash holds deleted files until the next start empties it.
	Trash string
}

// Install is one game install PMT has recorded.
type Install struct {
	ID   string `json:"id"`
	Game string `json:"game"`
	Name string `json:"name"`
	Path string `json:"path"`

	// Version is the last one that was typed or that the game's files named, and VersionAt when the
	// install had last been updated then. An install updated later is of another version.
	Version   string    `json:"version"`
	VersionAt time.Time `json:"versionAt"`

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

	// Disabled keeps the mod's place and files, and loads it neither in PMT nor in the game.
	Disabled bool `json:"disabled"`

	// External is a mod that PMT reads and never changes or publishes.
	External bool `json:"external"`

	// Base is the game version a patch's changes are counted from when the mod's descriptor gives
	// no readable supported version, or "" for none.
	Base string `json:"base"`
}

// PlainFolder is a folder of a workspace that is no mod, as one of scripts, code or assets.
type PlainFolder struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`

	// Color is an origin color slot, or a CSS color.
	Color string `json:"color"`
}

// Workspace is one recorded workspace: a game install and its mods.
type Workspace struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Install  string `json:"install"`
	Mods     []Mod  `json:"mods"`
	Language string `json:"language"`

	// Folder is the workspace's own folder in Documents. It is "" until PMT first writes there, and
	// is renamed with the workspace.
	Folder string `json:"folder"`

	// AgentFolder is the folder that the user picked for the workspace's agents to start in, or ""
	// for the one in Folder.
	AgentFolder string `json:"agentFolder"`

	AgentFolderColor string `json:"agentFolderColor"`

	// Folders are those the user added beside the mods. The agent folder is not among them.
	Folders []PlainFolder `json:"folders"`

	// GameColor is a slot or a CSS color, or "" for the game's own.
	GameColor string `json:"gameColor"`

	// Settings are the workspace's own values, each of which stands over the app's.
	Settings map[string]string `json:"settings"`

	// IgnoredPairs are sorted pairs of mods whose conflicts are ignored.
	IgnoredPairs [][2]string `json:"ignoredPairs"`

	// Closed is nil until the user first leaves the workspace.
	Closed *Closed `json:"closed"`
}

// Closed is how a workspace was when the user last left it, which its next opening is compared
// with.
type Closed struct {
	At time.Time `json:"at"`

	// Version is the game's, or "" where it was not known.
	Version string `json:"version"`

	// WorkshopTimes are when each Workshop copy was published, by the mod's id.
	WorkshopTimes map[string]time.Time `json:"workshopTimes"`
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

	// Section is the page of Settings it stands on: general, appearance, editor, checks, tools,
	// keyboard or agents.
	Section string `json:"section"`

	// Heading is "" for a setting that has its page to itself.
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

	// Words are what else a search finds the setting by, such as what other editors call it.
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
	{Key: "general.tips", Label: "Tips",
		Section: "general", Heading: "Onboarding", Type: "switch", Default: "true",
		Description: "Shows short explanations for new modders at the bottom of pages.",
		Words:       "guidance for new modders simple interface beginner novice tutorial learn help hints"},
	// It lists the pages that are hidden, so that a new page shows for everybody.
	{Key: "appearance.hiddenPages", Label: "Visible Pages",
		Section: "general", Heading: "Startup", Type: "pages", Default: "",
		Description: "The tabs in the top bar of a workspace.",
		Words:       "pages a workspace shows sidebar navigation hide"},
	{Key: "general.opensOn", Label: "Startup Page",
		Section: "general", Heading: "Startup", Type: "page", Default: "home",
		Description: "The page a workspace opens on.",
		Words:       "page it opens on start home first page"},
	{Key: "general.reopenTabs", Label: "Restore Tabs",
		Section: "general", Heading: "Startup", Type: "switch", Default: "true",
		Description: "Reopens the files you had open in Code when the workspace was last closed.",
		Words:       "reopen code's tabs files session"},
	{Key: "general.errorMessages", Label: "Error Notifications",
		Section: "general", Heading: "Notifications", Type: "switch", Default: "true",
		Description: "Shows a red message in the corner when something in PMT fails. When off, PMT only writes it to " +
			"its log.",
		Words: "show a message when something in pmt fails errors toasts messages"},

	{Key: "appearance.colorMode", Label: "Color Mode",
		Section: "appearance", Heading: "Theme", Type: "choice", Default: "dark",
		Choices: []Choice{
			{Value: "light", Label: "Light"},
			{Value: "dark", Label: "Dark"},
			{Value: "light-contrast", Label: "Light, high contrast"},
			{Value: "dark-contrast", Label: "Dark, high contrast"},
		},
		Description: "High contrast makes the text and borders of any theme stand out more.",
		Words:       "light or dark light mode dark mode night accessibility"},
	{Key: "appearance.theme", Label: "Color Theme",
		Section: "appearance", Heading: "Theme", Type: "theme", Default: "pmt",
		Description: "Sets the colors of PMT and its editor. Game Theme follows the open workspace's game.",
		Words:       "colors palette skin match the workspace's game theme game colors"},
	{Key: "appearance.modColors", Label: "Color Mods",
		Section: "appearance", Heading: "Theme", Type: "switch", Default: "true",
		Description: "Shows each mod's color on the border of its picture, on its dot and in the explorer.",
		Words:       "explorer mod colors color each top folder border dot"},
	{Key: "appearance.modNameColors", Label: "Color Mod Names",
		Section: "appearance", Heading: "Theme", Type: "switch", Default: "true",
		Description: "Shows a mod's name in its color, in lists and in problems.",
		Words:       "mod name colors text"},
	{Key: "appearance.scale", Label: "Zoom",
		Section: "appearance", Heading: "Interface", Type: "choice", Default: "100",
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
		Description: "Makes everything in PMT smaller or larger.",
		Words:       "interface scale size percent"},
	{Key: "code.panelTextSize", Label: "Panel Font Size",
		Section: "appearance", Heading: "Interface", Type: "number", Default: "13", Min: 10, Max: 20,
		Description: "The size of the text in the explorer and the panels, in pixels.",
		Words:       "explorer and panel text size sidebar"},
	{Key: "code.density", Label: "Row Density",
		Section: "appearance", Heading: "Interface", Type: "choice", Default: "default",
		Choices: []Choice{
			{Value: "compact", Label: "Compact"},
			{Value: "default", Label: "Default"},
			{Value: "relaxed", Label: "Relaxed"},
		},
		Description: "The height of a row in the explorer.",
		Words:       "explorer tree rows spacing"},

	{Key: "code.font", Label: "Font Family",
		Section: "editor", Heading: "Font", Type: "font", Default: "Geist Mono",
		Description: "Any font installed on this computer.",
		Words:       "editor font typeface monospace"},
	{Key: "code.editorTextSize", Label: "Font Size",
		Section: "editor", Heading: "Font", Type: "number", Default: "14", Min: 10, Max: 24,
		Description: "The size of the editor's text, in pixels.",
		Words:       "editor text size zoom"},
	{Key: "code.lineHeight", Label: "Line Height",
		Section: "editor", Heading: "Font", Type: "choice", Default: "compact",
		Choices:     []Choice{{Value: "compact", Label: "Compact"}, {Value: "roomy", Label: "Roomy"}},
		Description: "How much space there is between lines in the editor.",
		Words:       "spacing lines"},
	{Key: "code.indentWith", Label: "Indent Using",
		Section: "editor", Heading: "Editing", Type: "choice", Default: "tabs",
		Choices:     []Choice{{Value: "tabs", Label: "Tabs"}, {Value: "spaces", Label: "Spaces"}},
		Description: "The indentation of a new file. A file that is already indented keeps its own.",
		Words:       "indent with tab spaces"},
	{Key: "code.indentation", Label: "Tab Size",
		Section: "editor", Heading: "Editing", Type: "number", Default: "4", Min: 1, Max: 8,
		Description: "The number of spaces per indent level, and the width of a tab.",
		Words:       "indent size tab spaces"},
	{Key: "code.closeBrackets", Label: "Auto-Close Brackets",
		Section: "editor", Heading: "Editing", Type: "switch", Default: "true",
		Description: "Adds the closing } or quote when you type the opening one.",
		Words:       "close brackets and quotes braces pairs"},
	{Key: "code.complete", Label: "Suggestions",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Opens the suggestion list as you type. When off, press Ctrl Space to open it.",
		Words:       "completion list while typing autocomplete"},
	{Key: "code.predict", Label: "Inline Suggestions",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Shows the likeliest suggestion in grey ahead of the cursor. Tab accepts it.",
		Words:       "predicted text ghost"},
	{Key: "code.completionPictures", Label: "Image Previews",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Shows a thumbnail beside each image file in the suggestion list.",
		Words:       "pictures in the completion list texture dds icon thumbnail"},
	{Key: "code.signature", Label: "Parameter Hints",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Shows the parameters of an effect, scripted effect or scripted trigger as you type them.",
		Words:       "signature help arguments"},
	{Key: "code.hover", Label: "Hover Cards",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Shows what the word under the pointer is, where it is defined and its problems.",
		Words:       "tooltip documentation"},
	{Key: "code.textHints", Label: "Localization Hints",
		Section: "editor", Heading: "IntelliSense", Type: "switch", Default: "true",
		Description: "Shows the text of a localization key in grey after the key, in the workspace's language.",
		Words:       "text after localization keys loc yml inline preview"},
	{Key: "code.wordWrap", Label: "Word Wrap",
		Section: "editor", Heading: "Display", Type: "switch", Default: "false",
		Description: "Wraps lines that are wider than the editor.",
		Words:       "lines wrapping"},
	{Key: "code.minimap", Label: "Minimap",
		Section: "editor", Heading: "Display", Type: "switch", Default: "true",
		Description: "Shows a scaled-down view of the file at the editor's right edge.",
		Words:       "overview scroll"},
	{Key: "code.folding", Label: "Code Folding",
		Section: "editor", Heading: "Display", Type: "switch", Default: "true",
		Description: "Shows an arrow beside each block, to collapse it.",
		Words:       "collapse fold gutter"},
	{Key: "code.indentGuides", Label: "Indent Guides",
		Section: "editor", Heading: "Display", Type: "switch", Default: "true",
		Description: "Draws a line down each level of indentation.",
		Words:       "indentation lines"},
	{Key: "code.bracketColors", Label: "Bracket Colors",
		Section: "editor", Heading: "Display", Type: "switch", Default: "true",
		Description: "Colors each pair of { } by its nesting depth.",
		Words:       "bracket pair colors braces rainbow"},
	{Key: "code.whitespace", Label: "Whitespace",
		Section: "editor", Heading: "Display", Type: "switch", Default: "false",
		Description: "Shows spaces and tabs as marks. When off, only in the selection.",
		Words:       "show spaces and tabs invisible characters"},

	{Key: "code.checks", Label: "Enabled Checks",
		Section: "checks", Type: "checks", Default: "",
		Description: "Turning a check off hides its problems in the editor. Health still counts them.",
		Words:       "health checks diagnostics problems lint ignore"},

	{Key: "code.gameFiles", Label: "Game Files",
		Section: "tools", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Lists the game's own files under your mods, read-only.",
		Words:       "game files section vanilla"},
	{Key: "code.hideBinaries", Label: "Hide Binaries",
		Section: "tools", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Hides images, fonts and other files that are not text.",
		Words:       "images fonts dds files"},
	{Key: "code.hideDotFolders", Label: "Hide Dot Folders",
		Section: "tools", Heading: "Explorer", Type: "switch", Default: "false",
		Description: "Hides folders whose name starts with a dot, such as .workshop. .git is always hidden.",
		Words:       "hidden workshop github"},
	{Key: "code.stickyFolders", Label: "Sticky Scroll",
		Section: "tools", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Keeps a folder's name at the top while you scroll through its files.",
		Words:       "sticky folders"},
	{Key: "code.followFile", Label: "Auto Reveal",
		Section: "tools", Heading: "Explorer", Type: "switch", Default: "true",
		Description: "Selects a file in the explorer when you switch to its tab.",
		Words:       "follow the open file"},
	{Key: "code.wikiFollow", Label: "Follow Active File",
		Section: "tools", Heading: "Wiki", Type: "switch", Default: "true",
		Description: "Suggests wiki pages for the file you are editing.",
		Words:       "wiki follows the open file"},
	{Key: "visual.openVisual", Label: "Open in Visual View",
		Section: "tools", Heading: "Visual View", Type: "switch", Default: "false",
		Description: "Opens coat of arms files in the Visual view instead of as code.",
		Words:       "open drawable files in visual coats of arms"},
	{Key: "terminal.shell", Label: "Default Shell",
		Section: "tools", Heading: "Terminal", Type: "shell", Default: "",
		Description: "The shell a new terminal starts. By default, PowerShell on Windows and $SHELL on Linux.",
		Words:       "pwsh powershell bash zsh wsl program console"},

	{Key: "shortcuts.bindings", Label: "Keyboard Shortcuts",
		Section: "keyboard", AppOnly: true, Type: "shortcuts", Default: "",
		Description: "The keys of each command.",
		Words:       "keys keybindings hotkeys rebind"},

	{Key: "agents.allowed", Label: "Allowed Tools",
		Section: "agents", Heading: "Permissions", AppOnly: true, Type: "permissions", Default: "",
		Description: "Tools an agent may use without asking. Answer a request with Always allow to add one.",
		Words:       "allowed without asking always allow agents approve prompt"},
	{Key: "agents.shellAllowed", Label: "Allowed Commands",
		Section: "agents", Heading: "Permissions", AppOnly: true, Type: "permissions", Default: "",
		Description: "Claude runs a shell command that starts with one of these without asking you.",
		Words:       "shell commands allowed without asking bash terminal rules agents"},
	{Key: "agents.shellDenied", Label: "Blocked Commands",
		Section: "agents", Heading: "Permissions", AppOnly: true, Type: "permissions", Default: "",
		Description: "Claude never runs a shell command that starts with one of these.",
		Words:       "shell commands refused bash terminal deny refuse rules agents"},
	{Key: "agents.completion", Label: "Copilot Completions",
		Section: "agents", Heading: "Completion", AppOnly: true, Type: "switch", Default: "true",
		Description: "Suggests your next edit as you type. It needs Copilot's tab completion to be installed and " +
			"signed in.",
		Words: "tab completion from github copilot autocomplete suggestions ghost text inline predict ai"},
	{Key: "agents.following", Label: "Session Setup",
		Section: "agents", Heading: "Sessions", AppOnly: true, Type: "switch", Default: "true",
		Description: "Shows a collapsed line at the top of each session with its instruction files, skills and folder.",
		Words:       "show what each session follows agents agents.md claude.md files"},
	{Key: "agents.port", Label: "MCP Port",
		Section: "agents", Heading: "MCP", AppOnly: true, Type: "port", Default: "47820", Min: 1024, Max: 65535,
		Description: "The port of PMT's MCP server on 127.0.0.1. After a change, restart PMT and register it again " +
			"with each agent you run yourself.",
		Words: "agents server claude copilot codex"},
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
	folders := Folders{
		App:       filepath.Join(config, folder),
		Log:       filepath.Join(cache, folder),
		Documents: application.Path(application.PathDocuments),
	}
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
