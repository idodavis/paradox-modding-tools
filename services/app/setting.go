package app

import (
	"encoding/json"
	"fmt"
	"slices"

	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/program"
)

// A Setting is one row of the catalog: a choice of how PMT behaves, with what draws it in
// Settings. ListSettings gives it with its values, which are empty in the catalog itself.
type Setting struct {
	// Key is written as the section and what is set, as code.minimap.
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`

	// Section is the page of Settings the setting stands on, and Heading the heading it stands
	// under there.
	Section string `json:"section"`
	Heading string `json:"heading"`

	Control SettingControl `json:"control"`
	Default any            `json:"default"`

	// Choices are what a ControlChoice is picked from and what a ControlTicks ticks. List names
	// them where they are a list of the frontend's or of this computer, which may grow: themes,
	// pages, shells or languages. A ControlTicks with a List keeps what is not ticked, so that
	// what joins the list later is ticked.
	Choices []SettingChoice `json:"choices"`
	List    string          `json:"list"`

	// Min and Max are the range of a ControlNumber or a ControlPort.
	Min int `json:"min"`
	Max int `json:"max"`

	// Words are what the search also finds the setting by.
	Words string `json:"words"`

	Owner SettingOwner `json:"owner"`

	// Value is the value in force for the workspace asked for, and AppValue the one in force
	// wherever no workspace has its own.
	Value    any `json:"value"`
	AppValue any `json:"appValue"`

	// IsChanged is whether the user set the AppValue, and IsOwn whether the workspace has a value
	// of its own.
	IsChanged bool `json:"isChanged"`
	IsOwn     bool `json:"isOwn"`
}

// A SettingChoice is one value a setting may have, with the words for it.
type SettingChoice struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// A SettingControl is what a setting is changed with, and so what its value is.
type SettingControl string

// The controls of a setting. A switch has true or false, a choice one of its choices' values, a
// number and a port a whole number, a text a string, ticks and a list strings, and the shortcuts
// the keys of each command they were changed for.
const (
	ControlSwitch    SettingControl = "switch"
	ControlChoice    SettingControl = "choice"
	ControlNumber    SettingControl = "number"
	ControlPort      SettingControl = "port"
	ControlText      SettingControl = "text"
	ControlTicks     SettingControl = "ticks"
	ControlList      SettingControl = "list"
	ControlShortcuts SettingControl = "shortcuts"
)

// A SettingOwner is whom a setting is set for. The zero SettingOwner is the app, and any workspace
// may set it again for itself.
type SettingOwner string

// The owners of a setting that only one may set.
const (
	OwnerApp       SettingOwner = "app"
	OwnerWorkspace SettingOwner = "workspace"
)

// The keys of the settings that a service reads by name.
const (
	TipsSetting         = "general.tips"
	PortSetting         = "agents.port"
	ShellAllowedSetting = "agents.shellAllowed"
	ShellDeniedSetting  = "agents.shellDenied"
	LanguageSetting     = "workspace.language"
)

// The sections of the catalog.
const (
	sectionGeneral    = "general"
	sectionAppearance = "appearance"
	sectionCode       = "code"
	sectionKeyboard   = "keyboard"
	sectionAgents     = "agents"
	sectionWorkspace  = "workspace"
)

// catalog lists every setting, in the order Settings shows them.
var catalog = []Setting{
	{
		Key: TipsSetting, Label: "Tips for new modders", Section: sectionGeneral, Control: ControlSwitch, Default: true,
		Description: "One line at the foot of a page that says what is on screen. Nothing is hidden with them off.",
		Words:       "beginner newcomer guidance tutorial learn help hints",
	},
	{
		Key: "general.pages", Label: "Pages a workspace shows", Section: sectionGeneral, Control: ControlTicks,
		Default: []string{}, List: "pages",
		Description: "The pages the top bar has a tab for.",
		Words:       "tabs navigation hide",
	},
	{
		Key: "general.opensOn", Label: "A workspace opens on", Section: sectionGeneral, Control: ControlChoice,
		Default: "home", List: "pages",
		Description: "The page shown first. Where it is not shown, the first page that is.",
		Words:       "start home first page",
	},
	{
		Key: "general.reopenFiles", Label: "Open a workspace's files again", Section: sectionGeneral,
		Control: ControlSwitch, Default: true,
		Description: "A workspace opens with the files that were open when it was closed.",
		Words:       "tabs restore session",
	},

	{
		Key: "appearance.theme", Label: "Theme", Section: sectionAppearance, Heading: "Colors", Control: ControlChoice,
		Default: "pmt", List: "themes",
		Description: "The colors of every page and of the editor.",
		Words:       "colors palette skin game",
	},
	{
		Key: "appearance.mode", Label: "Light or dark", Section: sectionAppearance, Heading: "Colors",
		Control: ControlChoice, Default: "dark",
		Choices: []SettingChoice{
			{Value: "light", Label: "Light"},
			{Value: "dark", Label: "Dark"},
			{Value: "light-contrast", Label: "Light, high contrast"},
			{Value: "dark-contrast", Label: "Dark, high contrast"},
		},
		Words: "night mode contrast",
	},
	{
		Key: "appearance.modColors", Label: "Color mods by their place in the load order", Section: sectionAppearance,
		Heading: "Colors", Control: ControlSwitch, Default: true,
		Description: "The border of a mod's picture, or its dot, on every page.",
		Words:       "origin colors mods",
	},
	{
		Key: "appearance.modNames", Label: "Color mod names too", Section: sectionAppearance, Heading: "Colors",
		Control: ControlSwitch, Default: false,
		Description: "A mod's name in the same color, wherever it is written.",
		Words:       "origin colors mods names",
	},
	{
		Key: "appearance.scale", Label: "Interface scale", Section: sectionAppearance, Heading: "Size",
		Control: ControlChoice, Default: 100,
		Choices: []SettingChoice{
			{Value: 80, Label: "80%"},
			{Value: 90, Label: "90%"},
			{Value: 100, Label: "100%"},
			{Value: 110, Label: "110%"},
			{Value: 120, Label: "120%"},
			{Value: 130, Label: "130%"},
			{Value: 140, Label: "140%"},
			{Value: 150, Label: "150%"},
		},
		Words: "zoom size percent",
	},
	{
		Key: "appearance.panelTextSize", Label: "Explorer and panel text size", Section: sectionAppearance,
		Heading: "Size", Control: ControlNumber, Default: 13, Min: 10, Max: 20,
		Words: "font sidebar",
	},
	{
		Key: "appearance.density", Label: "Row density", Section: sectionAppearance, Heading: "Size",
		Control: ControlChoice, Default: "default",
		Choices: []SettingChoice{
			{Value: "compact", Label: "Compact"},
			{Value: "default", Label: "Default"},
			{Value: "relaxed", Label: "Relaxed"},
		},
		Description: "Compact fits more rows; relaxed is easier to hit.",
		Words:       "explorer tree rows spacing",
	},
	{
		Key: "appearance.font", Label: "Font", Section: sectionAppearance, Heading: "The editor's text",
		Control: ControlText, Default: "Geist Mono",
		Description: "Any font installed on this computer, by name.",
		Words:       "typeface monospace editor",
	},
	{
		Key: "appearance.textSize", Label: "Text size", Section: sectionAppearance, Heading: "The editor's text",
		Control: ControlNumber, Default: 14, Min: 10, Max: 24,
		Words: "font zoom editor",
	},
	{
		Key: "appearance.lineHeight", Label: "Line height", Section: sectionAppearance, Heading: "The editor's text",
		Control: ControlChoice, Default: "compact",
		Choices: []SettingChoice{{Value: "compact", Label: "Compact"}, {Value: "roomy", Label: "Roomy"}},
		Words:   "spacing lines editor",
	},

	{
		Key: "code.indentWith", Label: "Indent with", Section: sectionCode, Heading: "Typing", Control: ControlChoice,
		Default:     "tabs",
		Choices:     []SettingChoice{{Value: "tabs", Label: "Tabs"}, {Value: "spaces", Label: "Spaces"}},
		Description: "Where a file has no indentation of its own.",
		Words:       "tab spaces indent",
	},
	{
		Key: "code.indentSize", Label: "Indent size", Section: sectionCode, Heading: "Typing", Control: ControlNumber,
		Default: 4, Min: 1, Max: 8,
		Description: "The spaces an indent takes, and the width of a tab.",
		Words:       "tab width spaces",
	},
	{
		Key: "code.closeBrackets", Label: "Close brackets and quotes", Section: sectionCode, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "Typing { adds the }.",
		Words:       "braces pairs auto",
	},
	{
		Key: "code.completion", Label: "Completion list while typing", Section: sectionCode, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "Off, only Ctrl Space opens it.",
		Words:       "autocomplete suggestions intellisense",
	},
	{
		Key: "code.completionPictures", Label: "Pictures in the completion list", Section: sectionCode,
		Heading: "Typing", Control: ControlSwitch, Default: true,
		Description: "Beside each image file, while you type a path.",
		Words:       "image texture dds icon thumbnail",
	},
	{
		Key: "code.greyText", Label: "Grey text ahead of the cursor", Section: sectionCode, Heading: "Typing",
		Control: ControlTicks, Default: []string{"pmt", "copilot"},
		Choices: []SettingChoice{
			{Value: "pmt", Label: "PMT"},
			{Value: "copilot", Label: "GitHub Copilot"},
		},
		Description: "PMT's likeliest word, or the next edit from GitHub Copilot. Tab takes it.",
		Words:       "inline ghost suggestion predict tab completion ai",
	},
	{
		Key: "code.signatureHelp", Label: "Signature help", Section: sectionCode, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "What an effect or scripted macro takes, while you fill in its arguments.",
		Words:       "parameters arguments",
	},
	{
		Key: "code.hoverCards", Label: "Hover cards", Section: sectionCode, Heading: "Reading",
		Control: ControlSwitch, Default: true,
		Description: "What the word under the pointer is, where it is defined and its problems.",
		Words:       "tooltip documentation",
	},
	{
		Key: "code.textHints", Label: "Text after localization keys", Section: sectionCode, Heading: "Reading",
		Control: ControlSwitch, Default: true,
		Description: "A key's text in grey after it, in the workspace's language.",
		Words:       "localization loc yml inline hint",
	},
	{
		Key: "code.wordWrap", Label: "Word wrap", Section: sectionCode, Heading: "Reading", Control: ControlSwitch,
		Default: false,
		Words:   "lines wrapping",
	},
	{
		Key: "code.minimap", Label: "Minimap", Section: sectionCode, Heading: "Reading", Control: ControlSwitch,
		Default:     true,
		Description: "The whole file in small at the editor's right edge.",
		Words:       "overview scroll",
	},
	{
		Key: "code.folding", Label: "Folding", Section: sectionCode, Heading: "Reading", Control: ControlSwitch,
		Default:     true,
		Description: "A block's arrow in the gutter hides its lines.",
		Words:       "collapse fold gutter",
	},
	{
		Key: "code.drawn", Label: "Drawn in the script", Section: sectionCode, Heading: "Reading",
		Control: ControlTicks, Default: []string{"indentGuides", "bracketColors"},
		Choices: []SettingChoice{
			{Value: "indentGuides", Label: "Indent guides"},
			{Value: "bracketColors", Label: "Bracket pair colors"},
			{Value: "whitespace", Label: "Spaces and tabs"},
		},
		Words: "indentation lines braces rainbow whitespace invisible characters",
	},
	{
		Key: "code.explorerShown", Label: "Shown", Section: sectionCode, Heading: "Explorer", Control: ControlTicks,
		Default: []string{"gameFiles", "binaries", "dotFolders"},
		Choices: []SettingChoice{
			{Value: "gameFiles", Label: "Game files"},
			{Value: "binaries", Label: "Images and others that are not text"},
			{Value: "dotFolders", Label: "Folders whose name starts with a dot"},
		},
		Description: ".git is never shown.",
		Words:       "explorer vanilla images fonts dds hidden dot folders workshop",
	},
	{
		Key: "code.stickyFolders", Label: "Sticky folders", Section: sectionCode, Heading: "Explorer",
		Control: ControlSwitch, Default: true,
		Description: "A folder's name stays on top while you scroll its files.",
		Words:       "explorer scroll",
	},
	{
		Key: "code.follow", Label: "Follow the open file", Section: sectionCode, Heading: "Explorer",
		Control: ControlTicks, Default: []string{"explorer", "wiki"},
		Choices: []SettingChoice{{Value: "explorer", Label: "Explorer"}, {Value: "wiki", Label: "Wiki"}},
		Words:   "explorer reveal select wiki pages suggestions",
	},
	{
		Key: "code.coatsOpenAs", Label: "Open coats of arms as", Section: sectionCode, Heading: "Coats of arms",
		Control: ControlChoice, Default: "script",
		Choices:     []SettingChoice{{Value: "script", Label: "Script"}, {Value: "picture", Label: "Picture"}},
		Description: "The button on the file's tab switches to the other.",
		Words:       "visual view coat picture",
	},
	{
		Key: "code.shell", Label: "Default shell", Section: sectionCode, Heading: "Terminal", Control: ControlChoice,
		Default: "", List: "shells",
		Description: "The one New shell starts.",
		Words:       "terminal shell pwsh powershell bash zsh wsl program console",
	},

	{
		Key: "keyboard.shortcuts", Label: "Keyboard shortcuts", Section: sectionKeyboard, Control: ControlShortcuts,
		Default: map[string][]string{}, Owner: OwnerApp,
		Description: "The shortcuts changed from PMT's own, by command.",
		Words:       "keys keybindings hotkeys rebind",
	},

	{
		Key: PortSetting, Label: "Port", Section: sectionAgents, Control: ControlPort, Default: 47820, Min: 1024,
		Max: 65535, Owner: OwnerApp,
		Description: "Fixed, so an agent registers PMT once. PMT's tools listen on 127.0.0.1 only. A new port takes " +
			"effect when PMT starts again, and each agent is registered again.",
		Words: "mcp agents server claude copilot codex",
	},
	{
		Key: "agents.following", Label: "Show what each session follows", Section: sectionAgents,
		Control: ControlSwitch, Default: true, Owner: OwnerApp,
		Description: "Opens each session with a folded line naming the instruction files and skills its agent " +
			"follows, and the folder it started in.",
		Words: "agents instructions skills files",
	},
	{
		Key: "agents.allowed", Label: "Allowed without asking", Section: sectionAgents, Control: ControlList,
		Default: []string{}, Owner: OwnerApp,
		Description: "The tools an agent may use without asking, after you chose Always allow for them.",
		Words:       "permissions always allow tools approve",
	},
	{
		Key: ShellAllowedSetting, Label: "Shell commands allowed without asking", Section: sectionAgents,
		Control: ControlList, Default: []string{}, Owner: OwnerApp,
		Description: "A shell command that starts with one of these runs without asking you.",
		Words:       "permissions shell bash terminal command allow rules",
	},
	{
		Key: ShellDeniedSetting, Label: "Shell commands refused", Section: sectionAgents, Control: ControlList,
		Default: []string{}, Owner: OwnerApp,
		Description: "A shell command that starts with one of these is refused without asking you.",
		Words:       "permissions shell bash terminal command deny refuse block rules",
	},

	{
		Key: LanguageSetting, Label: "Localization language", Section: sectionWorkspace, Control: ControlChoice,
		Default: "english", List: "languages", Owner: OwnerWorkspace,
		Description: "For hover text, missing localization and a new mod's files.",
		Words:       "language localization english",
	},
}

// ListSettings returns the catalog, each setting with its values for a workspace, or for the app
// alone where the id is "". The choices of a setting whose list is this computer's are filled in:
// its shells, and the languages of the workspace's game. It is an error where no workspace has the
// id.
func (s *Service) ListSettings(workspaceID string) ([]Setting, error) {
	config := s.config.Config()

	var own map[string]any
	var languages []SettingChoice
	if workspaceID != "" {
		workspace, err := config.LookupWorkspace(workspaceID)
		if err != nil {
			return nil, err
		}

		own, languages = workspace.Settings, listLanguageChoices(config, workspace)
	}

	settings := slices.Clone(catalog)
	for position := range settings {
		setting := &settings[position]

		switch setting.List {
		case "shells":
			setting.Choices = listShellChoices()
		case "languages":
			setting.Choices = languages
		}

		_, setting.IsChanged = config.Settings[setting.Key]
		_, setting.IsOwn = own[setting.Key]
		setting.AppValue = ReadSetting[any](setting.Key, config.Settings)
		setting.Value = ReadSetting[any](setting.Key, own, config.Settings)
	}

	return settings, nil
}

// SaveSetting sets a setting, for the workspace with an id or for the app where the id is "". It
// is an error where the catalog has no such setting, where the setting is not set there, and where
// the value is not one its control gives. A setting the app is given its default for is one the
// user changed no longer, as after ResetSettings.
func (s *Service) SaveSetting(key string, value any, workspaceID string) error {
	setting, ok := lookupSetting(key)
	if !ok {
		return fmt.Errorf("the catalog has no setting %q", key)
	}
	if err := verifyOwner(setting, workspaceID); err != nil {
		return err
	}
	if !isValue(setting, value) {
		return fmt.Errorf("%v is no value of the setting %q", value, key)
	}
	if workspaceID == "" && isDefault(setting, value) {
		return s.ResetSettings([]string{key}, "")
	}

	return s.editSettings(workspaceID, func(settings map[string]any) { settings[key] = value })
}

// ResetSettings puts settings back, by their keys: for the app to the catalog's default, and for
// the workspace with an id to the value used everywhere.
func (s *Service) ResetSettings(keys []string, workspaceID string) error {
	return s.editSettings(workspaceID, func(settings map[string]any) {
		for _, key := range keys {
			delete(settings, key)
		}
	})
}

// editSettings changes the settings of a workspace, or the app's where the id is "".
func (s *Service) editSettings(workspaceID string, edit func(settings map[string]any)) error {
	if workspaceID == "" {
		return s.config.Edit(SectionSettings, func(config *Config) error {
			if config.Settings == nil {
				config.Settings = map[string]any{}
			}
			edit(config.Settings)

			return nil
		})
	}

	return s.config.Edit(SectionWorkspaces, func(config *Config) error {
		workspace, err := config.LookupWorkspace(workspaceID)
		if err != nil {
			return err
		}

		if workspace.Settings == nil {
			workspace.Settings = map[string]any{}
		}
		edit(workspace.Settings)

		return nil
	})
}

// ReadSetting returns the value of the setting with a key from the first of the given settings
// that has one, and the catalog's default where none has or what is kept is no such value. The
// settings are a workspace's and then the config's for a setting a workspace may set again.
func ReadSetting[T any](key string, settings ...map[string]any) T {
	kept := make([]any, 0, len(settings)+1)
	for _, values := range settings {
		kept = append(kept, values[key])
	}
	if setting, ok := lookupSetting(key); ok {
		kept = append(kept, setting.Default)
	}

	// The config is decoded with no type for a value, so each is made one of T through JSON, and
	// the default with them.
	for _, keptValue := range kept {
		if keptValue == nil {
			continue
		}

		var value T
		content, err := json.Marshal(keptValue)
		if err == nil && json.Unmarshal(content, &value) == nil {
			return value
		}
	}

	var none T

	return none
}

// isValue reports whether a value, as the frontend sends it, is one the setting's control gives.
func isValue(setting *Setting, value any) bool {
	switch setting.Control {
	case ControlSwitch:
		_, ok := value.(bool)

		return ok
	case ControlNumber, ControlPort:
		number, ok := value.(float64)

		return ok && number == float64(int(number)) && int(number) >= setting.Min && int(number) <= setting.Max
	case ControlChoice:
		// A list of the frontend's or of this computer is not known here, so any value of it
		// stands.
		return setting.List != "" || slices.ContainsFunc(setting.Choices, func(choice SettingChoice) bool {
			return fmt.Sprint(choice.Value) == fmt.Sprint(value)
		})
	case ControlText:
		_, ok := value.(string)

		return ok
	case ControlTicks, ControlList:
		_, ok := value.([]any)

		return ok
	case ControlShortcuts:
		_, ok := value.(map[string]any)

		return ok
	}

	return false
}

// isDefault reports whether a value, as the frontend sends it, is the setting's default. The two
// are compared as JSON, since a number and a list arrive as other types than the catalog's.
func isDefault(setting *Setting, value any) bool {
	sent, err := json.Marshal(value)
	kept, defaultErr := json.Marshal(setting.Default)

	return err == nil && defaultErr == nil && string(sent) == string(kept)
}

func lookupSetting(key string) (*Setting, bool) {
	position := slices.IndexFunc(catalog, func(setting Setting) bool { return setting.Key == key })
	if position < 0 {
		return nil, false
	}

	return &catalog[position], true
}

func verifyOwner(setting *Setting, workspaceID string) error {
	switch {
	case setting.Owner == OwnerApp && workspaceID != "":
		return fmt.Errorf("the setting %q is set for every workspace alike", setting.Key)
	case setting.Owner == OwnerWorkspace && workspaceID == "":
		return fmt.Errorf("the setting %q is set for one workspace", setting.Key)
	}

	return nil
}

// listShellChoices returns the shells of this computer, after the choice that leaves it to PMT.
func listShellChoices() []SettingChoice {
	choices := []SettingChoice{{Value: "", Label: "Found by PMT"}}
	for _, shell := range program.ListInstalledShells() {
		choices = append(choices, SettingChoice{Value: shell.Path, Label: shell.Name})
	}

	return choices
}

// listLanguageChoices returns the languages a workspace's game is localized in, and none where
// its install is gone.
func listLanguageChoices(config *Config, workspace *Workspace) []SettingChoice {
	kept, err := config.LookupInstall(workspace.InstallID)
	if err != nil {
		return nil
	}

	game, ok := install.LookupGame(kept.Game)
	if !ok {
		return nil
	}

	var choices []SettingChoice
	for _, language := range install.ListLanguages(game, kept.Folder) {
		choices = append(choices, SettingChoice{Value: string(language), Label: language.Describe()})
	}

	return choices
}
