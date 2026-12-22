package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/internal/schema"
)

// A Setting is one row of the catalog: a choice of how PMT behaves, with what draws it in
// Settings. ListSettings gives it with its values, which are empty in the catalog itself.
type Setting struct {
	Key         SettingKey `json:"key"`
	Label       string     `json:"label"`
	Description string     `json:"description"`

	// Section is the page of Settings the setting stands on, and Heading the heading it stands
	// under there.
	Section SettingSection `json:"section"`
	Heading string         `json:"heading"`

	Control SettingControl `json:"control"`
	Default any            `json:"default"`

	// Choices are what a ControlChoice is picked from and what a ControlTicks ticks. List names
	// them where they are a list of the frontend's or of this computer, which may grow: themes,
	// pages, shells or languages. A ControlTicks with a List keeps what is not ticked, so that
	// what joins the list later is ticked.
	Choices []SettingChoice `json:"choices"`
	List    string          `json:"list"`

	// Min and Max are the range of a ControlNumber, a ControlPort or a ControlIndent's size.
	Min int `json:"min"`
	Max int `json:"max"`

	// Words are what the search also finds the setting by.
	Words string `json:"words"`

	// IsSampled is whether Settings shows the setting at work, in a few lines of script beside it.
	IsSampled bool `json:"isSampled"`

	Owner SettingOwner `json:"owner"`

	// Value is the value in force for the workspace asked for, and AppValue the one in force
	// wherever no workspace has its own.
	Value    any `json:"value"`
	AppValue any `json:"appValue"`

	// IsChanged is whether the user set the AppValue, and IsOwn whether the workspace has a value
	// of its own.
	IsChanged bool `json:"isChanged"`
	IsOwn     bool `json:"isOwn"`

	// CanOwn is whether the workspace asked for may still set the setting for itself, and
	// WorkspaceID the workspace that SaveSetting sets the value in force for, "" for the app.
	CanOwn      bool   `json:"canOwn"`
	WorkspaceID string `json:"workspaceId"`
}

// A SettingChoice is one value a setting may have, with the words for it.
type SettingChoice struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// A SettingControl is what a setting is changed with, and so what its value is.
type SettingControl string

// The controls of a setting. A switch has true or false, a choice one of its choices' values, a
// number and a port a whole number, a text a string, ticks and a list strings, an indent "with",
// one of its choices' values, and "size", a whole number, and the shortcuts the keys of each
// command they were changed for.
const (
	ControlSwitch    SettingControl = "switch"
	ControlChoice    SettingControl = "choice"
	ControlNumber    SettingControl = "number"
	ControlPort      SettingControl = "port"
	ControlText      SettingControl = "text"
	ControlTicks     SettingControl = "ticks"
	ControlList      SettingControl = "list"
	ControlIndent    SettingControl = "indent"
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

// A SettingKey names a setting, as its section and what is set: code.minimap.
type SettingKey string

// The keys of the settings, in the catalog's order. A service and the frontend read a setting by
// its constant.
const (
	TipsSetting               SettingKey = "general.tips"
	PagesSetting              SettingKey = "general.pages"
	OpensOnSetting            SettingKey = "general.opensOn"
	ReopenFilesSetting        SettingKey = "general.reopenFiles"
	ThemeSetting              SettingKey = "appearance.theme"
	ModeSetting               SettingKey = "appearance.mode"
	ModColorsSetting          SettingKey = "appearance.modColors"
	ModNamesSetting           SettingKey = "appearance.modNames"
	ScaleSetting              SettingKey = "appearance.scale"
	PanelTextSizeSetting      SettingKey = "appearance.panelTextSize"
	DensitySetting            SettingKey = "appearance.density"
	FontSetting               SettingKey = "appearance.font"
	TextSizeSetting           SettingKey = "appearance.textSize"
	LineHeightSetting         SettingKey = "appearance.lineHeight"
	IndentSetting             SettingKey = "code.indent"
	CloseBracketsSetting      SettingKey = "code.closeBrackets"
	CompletionSetting         SettingKey = "code.completion"
	CompletionPicturesSetting SettingKey = "code.completionPictures"
	GreyTextSetting           SettingKey = "code.greyText"
	SignatureHelpSetting      SettingKey = "code.signatureHelp"
	HoverCardsSetting         SettingKey = "code.hoverCards"
	TextHintsSetting          SettingKey = "code.textHints"
	WordWrapSetting           SettingKey = "code.wordWrap"
	MinimapSetting            SettingKey = "code.minimap"
	FoldingSetting            SettingKey = "code.folding"
	DrawnSetting              SettingKey = "code.drawn"
	FindingsSetting           SettingKey = "code.findings"
	ExplorerShownSetting      SettingKey = "code.explorerShown"
	StickyFoldersSetting      SettingKey = "code.stickyFolders"
	FollowSetting             SettingKey = "code.follow"
	CoatsOpenAsSetting        SettingKey = "code.coatsOpenAs"
	ShellSetting              SettingKey = "code.shell"
	ShortcutsSetting          SettingKey = "keyboard.shortcuts"
	PortSetting               SettingKey = "agents.port"
	FollowingSetting          SettingKey = "agents.following"
	AllowedSetting            SettingKey = "agents.allowed"
	ShellAllowedSetting       SettingKey = "agents.shellAllowed"
	ShellDeniedSetting        SettingKey = "agents.shellDenied"
	LanguageSetting           SettingKey = "workspace.language"
)

// A SettingSection is a page of Settings, by the settings that stand on it.
type SettingSection string

// The sections of the catalog, in the order Settings lists them.
const (
	GeneralSection    SettingSection = "general"
	AppearanceSection SettingSection = "appearance"
	CodeSection       SettingSection = "code"
	KeyboardSection   SettingSection = "keyboard"
	AgentsSection     SettingSection = "agents"
	WorkspaceSection  SettingSection = "workspace"
)

// catalog lists every setting, in the order Settings shows them.
var catalog = []Setting{
	{
		Key: TipsSetting, Label: "Tips for new modders", Section: GeneralSection, Control: ControlSwitch, Default: true,
		Description: "One line at the foot of a page that says what is on screen. Nothing is hidden with them off.",
		Words:       "beginner newcomer guidance tutorial learn help hints",
	},
	{
		Key: PagesSetting, Label: "Pages a workspace shows", Section: GeneralSection, Control: ControlTicks,
		Default: []string{}, List: "pages",
		Description: "The pages the top bar has a tab for.",
		Words:       "tabs navigation hide",
	},
	{
		Key: OpensOnSetting, Label: "A workspace opens on", Section: GeneralSection, Control: ControlChoice,
		Default: "home", List: "pages",
		Description: "The page shown first. Where it is not shown, the first page that is.",
		Words:       "start home first page",
	},
	{
		Key: ReopenFilesSetting, Label: "Open a workspace's files again", Section: GeneralSection,
		Control: ControlSwitch, Default: true,
		Description: "A workspace opens with the files that were open when it was closed.",
		Words:       "tabs restore session",
	},

	{
		Key: ThemeSetting, Label: "Theme", Section: AppearanceSection, Heading: "Colors", Control: ControlChoice,
		Default: "pmt", List: "themes",
		Description: "The colors of every page and of the editor.",
		Words:       "colors palette skin game",
	},
	{
		Key: ModeSetting, Label: "Light or dark", Section: AppearanceSection, Heading: "Colors",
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
		Key: ModColorsSetting, Label: "Color mods by their place in the load order", Section: AppearanceSection,
		Heading: "Colors", Control: ControlSwitch, Default: true,
		Description: "The border of a mod's picture, or its dot, on every page.",
		Words:       "origin colors mods",
	},
	{
		Key: ModNamesSetting, Label: "Color mod names too", Section: AppearanceSection, Heading: "Colors",
		Control: ControlSwitch, Default: true,
		Description: "A mod's name in the same color, wherever it is written.",
		Words:       "origin colors mods names",
	},
	{
		Key: ScaleSetting, Label: "Interface scale", Section: AppearanceSection, Heading: "Size",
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
		Key: PanelTextSizeSetting, Label: "Explorer and panel text size", Section: AppearanceSection,
		Heading: "Size", Control: ControlNumber, Default: 13, Min: 10, Max: 20,
		Words: "font sidebar",
	},
	{
		Key: DensitySetting, Label: "Row density", Section: AppearanceSection, Heading: "Size",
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
		Key: FontSetting, Label: "Font", Section: AppearanceSection, Heading: "The editor's text",
		Control: ControlText, Default: "Geist Mono", IsSampled: true,
		Description: "Any font installed on this computer, by name.",
		Words:       "typeface monospace editor",
	},
	{
		Key: TextSizeSetting, Label: "Text size", Section: AppearanceSection, Heading: "The editor's text",
		Control: ControlNumber, Default: 14, Min: 10, Max: 24, IsSampled: true,
		Words: "font zoom editor",
	},
	{
		Key: LineHeightSetting, Label: "Line height", Section: AppearanceSection, Heading: "The editor's text",
		Control: ControlChoice, Default: 1.35, IsSampled: true,
		// A choice's value is a line's height in text sizes.
		Choices: []SettingChoice{{Value: 1.35, Label: "Compact"}, {Value: 1.6, Label: "Roomy"}},
		Words:   "spacing lines editor",
	},

	{
		Key: IndentSetting, Label: "Indent with", Section: CodeSection, Heading: "Typing", Control: ControlIndent,
		Default: map[string]any{"with": "tabs", "size": 4}, Min: 1, Max: 8,
		Choices:     []SettingChoice{{Value: "tabs", Label: "Tabs"}, {Value: "spaces", Label: "Spaces"}},
		Description: "Where a file has no indentation of its own. The number is an indent's spaces, and a tab's width.",
		Words:       "tab spaces indent size width",
	},
	{
		Key: CloseBracketsSetting, Label: "Close brackets and quotes", Section: CodeSection, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "Typing { adds the }.",
		Words:       "braces pairs auto",
	},
	{
		Key: CompletionSetting, Label: "Completion list while typing", Section: CodeSection, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "Off, only Ctrl Space opens it.",
		Words:       "autocomplete suggestions intellisense",
	},
	{
		Key: CompletionPicturesSetting, Label: "Pictures in the completion list", Section: CodeSection,
		Heading: "Typing", Control: ControlSwitch, Default: true,
		Description: "Beside each image file, while you type a path.",
		Words:       "image texture dds icon thumbnail",
	},
	{
		Key: GreyTextSetting, Label: "Grey text ahead of the cursor", Section: CodeSection, Heading: "Typing",
		Control: ControlTicks, Default: []string{"pmt", "copilot"},
		Choices: []SettingChoice{
			{Value: "pmt", Label: "PMT"},
			{Value: "copilot", Label: "GitHub Copilot"},
		},
		Description: "PMT's likeliest word, or the next edit from GitHub Copilot. Tab takes it.",
		Words:       "inline ghost suggestion predict tab completion ai",
	},
	{
		Key: SignatureHelpSetting, Label: "Signature help", Section: CodeSection, Heading: "Typing",
		Control: ControlSwitch, Default: true,
		Description: "What an effect or scripted macro takes, while you fill in its arguments.",
		Words:       "parameters arguments",
	},
	{
		Key: HoverCardsSetting, Label: "Hover cards", Section: CodeSection, Heading: "Reading",
		Control: ControlSwitch, Default: true,
		Description: "What the word under the pointer is, where it is defined and its problems.",
		Words:       "tooltip documentation",
	},
	{
		Key: TextHintsSetting, Label: "Text after localization keys", Section: CodeSection, Heading: "Reading",
		Control: ControlSwitch, Default: true,
		Description: "A key's text in grey after it, in the workspace's language.",
		Words:       "localization loc yml inline hint",
	},
	{
		Key: WordWrapSetting, Label: "Word wrap", Section: CodeSection, Heading: "Reading", Control: ControlSwitch,
		Default: false,
		Words:   "lines wrapping",
	},
	{
		Key: MinimapSetting, Label: "Minimap", Section: CodeSection, Heading: "Reading", Control: ControlSwitch,
		Default:     true,
		Description: "The whole file in small at the editor's right edge.",
		Words:       "overview scroll",
	},
	{
		Key: FoldingSetting, Label: "Folding", Section: CodeSection, Heading: "Reading", Control: ControlSwitch,
		Default:     true,
		Description: "A block's arrow in the gutter hides its lines.",
		Words:       "collapse fold gutter",
	},
	{
		Key: DrawnSetting, Label: "Drawn in the script", Section: CodeSection, Heading: "Reading",
		Control: ControlTicks, Default: []string{"indentGuides", "bracketColors"},
		Choices: []SettingChoice{
			{Value: "indentGuides", Label: "Indent guides"},
			{Value: "bracketColors", Label: "Bracket pair colors"},
			{Value: "whitespace", Label: "Spaces and tabs"},
		},
		Words: "indentation lines braces rainbow whitespace invisible characters",
	},
	{
		Key: FindingsSetting, Label: "Problems the editor shows", Section: CodeSection, Heading: "Reading",
		Control: ControlTicks, Default: []string{}, List: "checks",
		Description: "What PMT underlines in a mod's file and lists in Problems. Health counts every one, shown " +
			"here or not.",
		Words: "problems checks findings errors warnings underline squiggle diagnostics lint",
	},
	{
		Key: ExplorerShownSetting, Label: "Shown", Section: CodeSection, Heading: "Explorer", Control: ControlTicks,
		Default: []string{"gameFiles", "binaries", "dotFolders"},
		Choices: []SettingChoice{
			{Value: "gameFiles", Label: "Game files"},
			{Value: "binaries", Label: "Images and others that are not text"},
			{Value: "dotFolders", Label: "Dot folders"},
		},
		Description: "A dot folder's name starts with a dot. .git is never shown.",
		Words:       "explorer vanilla images fonts dds hidden dot folders workshop",
	},
	{
		Key: StickyFoldersSetting, Label: "Sticky folders", Section: CodeSection, Heading: "Explorer",
		Control: ControlSwitch, Default: true,
		Description: "A folder's name stays on top while you scroll its files.",
		Words:       "explorer scroll",
	},
	{
		Key: FollowSetting, Label: "Follow the open file", Section: CodeSection, Heading: "Explorer",
		Control: ControlTicks, Default: []string{"explorer", "wiki"},
		Choices: []SettingChoice{{Value: "explorer", Label: "Explorer"}, {Value: "wiki", Label: "Wiki"}},
		Words:   "explorer reveal select wiki pages suggestions",
	},
	{
		Key: CoatsOpenAsSetting, Label: "Open them as", Section: CodeSection, Heading: "Coats of arms",
		Control: ControlChoice, Default: "script",
		Choices:     []SettingChoice{{Value: "script", Label: "Script"}, {Value: "picture", Label: "Picture"}},
		Description: "The button on the file's tab switches to the other.",
		Words:       "visual view coat picture",
	},
	{
		Key: ShellSetting, Label: "Default shell", Section: CodeSection, Heading: "Terminal", Control: ControlChoice,
		Default: ShellFoundByPMT, List: "shells",
		Description: "The one New shell starts.",
		Words:       "terminal shell pwsh powershell bash zsh wsl program console",
	},

	{
		Key: ShortcutsSetting, Label: "Keyboard shortcuts", Section: KeyboardSection, Control: ControlShortcuts,
		Default: map[string][]string{}, Owner: OwnerApp,
		Description: "A shortcut works where its command applies. Click one to press new keys: Escape keeps the " +
			"old ones, and Backspace takes them off.",
		Words: "keys keybindings hotkeys rebind",
	},

	{
		Key: PortSetting, Label: "Port", Section: AgentsSection, Control: ControlPort, Default: 47820, Min: 1024,
		Max: 65535, Owner: OwnerApp,
		Description: "Fixed, so an agent registers PMT once. PMT's tools listen on 127.0.0.1 only. A new port takes " +
			"effect when PMT starts again, and each agent is registered again.",
		Words: "mcp agents server claude copilot codex",
	},
	{
		Key: FollowingSetting, Label: "Show what each session follows", Section: AgentsSection,
		Control: ControlSwitch, Default: true, Owner: OwnerApp,
		Description: "Opens each session with a folded line naming the instruction files and skills its agent " +
			"follows, and the folder it started in.",
		Words: "agents instructions skills files",
	},
	{
		Key: AllowedSetting, Label: "Allowed without asking", Section: AgentsSection, Control: ControlList,
		Default: []string{}, Owner: OwnerApp,
		Description: "The tools an agent may use without asking, after you chose Always allow for them.",
		Words:       "permissions always allow tools approve",
	},
	{
		Key: ShellAllowedSetting, Label: "Shell commands allowed without asking", Section: AgentsSection,
		Control: ControlList, Default: []string{}, Owner: OwnerApp,
		Description: "A shell command that starts with one of these runs without asking you.",
		Words:       "permissions shell bash terminal command allow rules",
	},
	{
		Key: ShellDeniedSetting, Label: "Shell commands refused", Section: AgentsSection, Control: ControlList,
		Default: []string{}, Owner: OwnerApp,
		Description: "A shell command that starts with one of these is refused without asking you.",
		Words:       "permissions shell bash terminal command deny refuse block rules",
	},

	{
		Key: LanguageSetting, Label: "Localization language", Section: WorkspaceSection, Control: ControlChoice,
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

	var own map[SettingKey]any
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
		case "checks":
			setting.Choices = listCheckChoices()
		case "languages":
			setting.Choices = languages
		}

		_, setting.IsChanged = config.Settings[setting.Key]
		_, setting.IsOwn = own[setting.Key]
		setting.CanOwn = workspaceID != "" && setting.Owner == "" && !setting.IsOwn
		if setting.IsOwn || setting.Owner == OwnerWorkspace {
			setting.WorkspaceID = workspaceID
		}
		setting.AppValue = ReadSetting[any](setting.Key, config.Settings)
		setting.Value = ReadSetting[any](setting.Key, own, config.Settings)
	}

	return settings, nil
}

// SaveSetting sets a setting, for the workspace with an id or for the app where the id is "". It
// is an error where the catalog has no such setting, where the setting is not set there, and where
// the value is not one its control gives. A setting the app is given its default for is one the
// user changed no longer, as after ResetSettings.
func (s *Service) SaveSetting(key SettingKey, value any, workspaceID string) error {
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
		return s.ResetSettings([]SettingKey{key}, "")
	}

	return s.editSettings(workspaceID, func(settings map[SettingKey]any) { settings[key] = value })
}

// ResetSettings puts settings back, by their keys: for the app to the catalog's default, and for
// the workspace with an id to the value used everywhere.
func (s *Service) ResetSettings(keys []SettingKey, workspaceID string) error {
	return s.editSettings(workspaceID, func(settings map[SettingKey]any) {
		for _, key := range keys {
			delete(settings, key)
		}
	})
}

// editSettings changes the settings of a workspace, or the app's where the id is "".
func (s *Service) editSettings(workspaceID string, edit func(settings map[SettingKey]any)) error {
	if workspaceID == "" {
		return s.config.Edit(SectionSettings, func(config *Config) error {
			if config.Settings == nil {
				config.Settings = map[SettingKey]any{}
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
			workspace.Settings = map[SettingKey]any{}
		}
		edit(workspace.Settings)

		return nil
	})
}

// ReadSetting returns the value of the setting with a key from the first of the given settings
// that has one, and the catalog's default where none has or what is kept is no such value. The
// settings are a workspace's and then the config's for a setting a workspace may set again.
func ReadSetting[T any](key SettingKey, settings ...map[SettingKey]any) T {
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

// ReadWorkspaceSetting returns the value of a setting for the workspace with an id: its own where
// it has one, else the app's, else the catalog's default. An id no workspace has reads the app's.
func ReadWorkspaceSetting[T any](config *Config, workspaceID string, key SettingKey) T {
	var own map[SettingKey]any
	if workspace, err := config.LookupWorkspace(workspaceID); err == nil {
		own = workspace.Settings
	}

	return ReadSetting[T](key, own, config.Settings)
}

// isValue reports whether a value, as the frontend sends it, is one the setting's control gives.
func isValue(setting *Setting, value any) bool {
	switch setting.Control {
	case ControlSwitch:
		_, ok := value.(bool)

		return ok
	case ControlNumber, ControlPort:
		return isNumber(setting, value)
	case ControlChoice:
		// A list of the frontend's or of this computer is not known here, so any value of it
		// stands.
		return setting.List != "" || isChoice(setting, value)
	case ControlIndent:
		indent, ok := value.(map[string]any)

		return ok && isChoice(setting, indent["with"]) && isNumber(setting, indent["size"])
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

// isNumber reports whether a value is a whole number in the setting's range.
func isNumber(setting *Setting, value any) bool {
	number, ok := value.(float64)

	return ok && number == float64(int(number)) && int(number) >= setting.Min && int(number) <= setting.Max
}

func isChoice(setting *Setting, value any) bool {
	return slices.ContainsFunc(setting.Choices, func(choice SettingChoice) bool {
		return fmt.Sprint(choice.Value) == fmt.Sprint(value)
	})
}

// isDefault reports whether a value, as the frontend sends it, is the setting's default. The two
// are compared as JSON, since a number and a list arrive as other types than the catalog's.
func isDefault(setting *Setting, value any) bool {
	sent, err := json.Marshal(value)
	kept, defaultErr := json.Marshal(setting.Default)

	return err == nil && defaultErr == nil && string(sent) == string(kept)
}

func lookupSetting(key SettingKey) (*Setting, bool) {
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

// ShellFoundByPMT is the "Default shell" setting's value that names no shell, and leaves it to PMT.
// It is not "", which the frontend's control for a choice takes as nothing chosen.
const ShellFoundByPMT = "found"

// listShellChoices returns the shells of this computer, after the choice that leaves it to PMT.
func listShellChoices() []SettingChoice {
	choices := []SettingChoice{{Value: ShellFoundByPMT, Label: "Found by PMT"}}
	for _, shell := range program.ListInstalledShells() {
		choices = append(choices, SettingChoice{Value: shell.Path, Label: shell.Name})
	}

	return choices
}

// listCheckChoices returns the checks an editor shows the findings of, in the order of their
// titles: every one but those of the conflicts, which no file tells by itself.
func listCheckChoices() []SettingChoice {
	// The facts are PMT's own files, which a test of schema reads, so they are read here too.
	checks, _ := schema.ListChecks()

	var choices []SettingChoice
	for id, check := range checks {
		if check.Question != schema.QuestionConflicts {
			choices = append(choices, SettingChoice{Value: id, Label: check.Title})
		}
	}
	slices.SortFunc(choices, func(choice, other SettingChoice) int { return cmp.Compare(choice.Label, other.Label) })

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
