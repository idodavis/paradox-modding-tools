package mcp

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// instructions are what an agent is told on connecting. The first paragraph stands alone, since
// Codex may read no more of them.
const instructions = `PMT (Paradox Modding Tools) is the user's program for modding Crusader Kings III, Victoria 3 and ` +
	`Europa Universalis V. Their workspace is open in it: one installed game and the mods loaded over it. PMT's tools ` +
	`answer from its own reading of the game's script and of every mod. Find a key with them and never invent one. ` +
	`Judge a file before you call a change done. Write only in the user's own mods.

- Keys: find_definitions, lookup_definition and list_references say what there is, where it is and what uses it. A ` +
	`key they do not find is not in this workspace.
- Problems: judge_file gives the problems of a file, or of a text before you write it. Fix those you brought in.
- Writing: only the user's own mods change. The game's files and an external mod's are read only, and a change there ` +
	`is refused or undone. apply_edit, apply_fix and write_missing_texts first say what they would change, with a ` +
	`token, and change it when called again with the token. They leave a file alone that has changes the user has not ` +
	`saved.
- Your own files: keep the scripts, plans and notes you write in the folder you started in, the workspace's agent ` +
	`folder, and never in a mod, where the game would read them.
- A mod's own instructions: a mod may have an AGENTS.md or a CLAUDE.md. Read it before you change that mod.
- What is the user's to do: save the text in their editor, upload to Steam and change PMT's settings. Never do these ` +
	`for them.

Before you override a definition of the game or add one, read_guide with the topic rules says which copy the game uses. ` +
	`With the topic workspace it lists the mods, their folders and the game's databases, with the topic workflow it ` +
	`says how to make a change with PMT, and with the topic pages what each page of PMT is for. describe_view says ` +
	`which page the user is looking at.`

const workflowGuide = `How to make a change with PMT:
1. Find what to change. find_definitions finds a definition by its key, lookup_definition says where it is defined and ` +
	`which copy the game uses, and list_references what uses it. list_definitions lists what a file defines, find_files ` +
	`finds a file by its name, and read_file reads one with the changes the user has not saved.
2. Learn how the game writes it. The game's own definitions of the same database are the best examples, and an .info or ` +
	`readme file in their folder may say what each key takes. lookup_definition says which scopes an effect, a trigger ` +
	`or an event target works in and leads to. list_copies says which of the files at one path the game reads.
3. Judge it before you write it: judge_file takes the text a file would have.
4. Write it in the mod it belongs to, with your own tools or with apply_edit. The topic rules says what the game does ` +
	`with several copies of one key.
5. Judge every file you changed, and fix the problems you brought in. apply_fix makes the fixes PMT has, and ` +
	`list_checks says what each check looks for.

Localization: the topic workspace says which folder of a mod it goes in. Each file begins with l_<language>: and is ` +
	`saved in UTF-8 with a byte order mark. write_missing_texts adds the keys a language lacks, with their English text ` +
	`for you to translate.`

type guideRequest struct {
	Topic string `json:"topic" jsonschema:"workflow for how to make a change, rules for which copy of a definition the game uses, workspace for the mods, the folders and the databases, or pages for PMT's pages and what show takes"`
}

// readGuide answers read_guide.
func (s *Service) readGuide(request guideRequest) (string, error) {
	switch request.Topic {
	case "workflow":
		return workflowGuide, nil
	case "pages":
		pages, err := s.listPages()

		return describePages(pages), err
	}

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	switch request.Topic {
	case "rules":
		return describeRules(open.LoadOrder.Schema), nil
	case "workspace":
		return s.describeWorkspace(open), nil
	}

	return "", fmt.Errorf("the guide has no topic %q; it has workflow, rules, workspace and pages", request.Topic)
}

// describeRules returns which copy of a key the game uses, with the folders each rule holds in, and
// the entry modes the game reads.
func describeRules(gameSchema *schema.Schema) string {
	foldersByRule := splitFolders(gameSchema.Databases, func(database *schema.Database) string { return database.WinnerRule })
	foldersByModes := splitFolders(gameSchema.Databases, func(database *schema.Database) string { return database.TakesEntryModes })
	localizationRule := cmp.Or(gameSchema.LocalizationWinnerRule, gameSchema.WinnerRule)
	foldersByRule[localizationRule] = append(foldersByRule[localizationRule], loc.LocalizationFolder)

	lines := []string{"A file of a mod stands in place of the game's file at the same path. Where several files define one " +
		"key, the folder says which copy the game uses."}
	for _, winnerRule := range slices.Sorted(maps.Keys(foldersByRule)) {
		reason, ok := gameSchema.WinnerReasons[winnerRule]
		if !ok {
			continue
		}

		// What follows the first sentence compares two copies.
		filled := document.JoinSentence(document.FillSentence(reason.Sentence, "each folder below"))
		sentence, _, _ := strings.Cut(filled, ". ")
		lines = append(lines, "", strings.TrimSuffix(sentence, ".")+":", joinFolders(foldersByRule[winnerRule]))
	}
	if len(gameSchema.EntryModes) == 0 {
		return strings.Join(lines, "\n")
	}

	lines = append(lines, "", "A definition's key may have an entry mode before it, as in REPLACE:my_key = { }. Each does one "+
		"thing to a definition that is there and another where there is none:")
	for _, entryMode := range gameSchema.EntryModes {
		lines = append(lines, fmt.Sprintf("- %s: %s, and %s where there is none", entryMode.Key, entryMode.Found, entryMode.Missing))
	}

	if replaced := foldersByModes[schema.EntryModesReplace]; len(replaced) > 0 {
		lines = append(lines, "", "In these folders every entry mode replaces the definition whole:", joinFolders(replaced))
	}

	return strings.Join(append(lines, "", "These folders take no entry mode:",
		joinFolders(foldersByModes[schema.EntryModesNone])), "\n")
}

// splitFolders returns the folders of the databases by what a field of each database says. Where
// two databases of one folder differ, as traits and trait groups do, each is named with it.
func splitFolders(databases map[string]*schema.Database, readField func(database *schema.Database) string) map[string][]string {
	folders := map[string][]string{}
	for key, database := range databases {
		if !database.HasFiles() {
			continue
		}

		folder := cmp.Or(database.Folder, database.File)
		for _, other := range databases {
			if other.HasFiles() && cmp.Or(other.Folder, other.File) == folder && readField(other) != readField(database) {
				folder = key + " in " + folder

				break
			}
		}
		folders[readField(database)] = append(folders[readField(database)], folder)
	}

	return folders
}

func joinFolders(folders []string) string {
	slices.Sort(folders)

	return strings.Join(slices.Compact(folders), ", ")
}

// describeWorkspace returns the open workspace's game, its mods and their folders, and the
// databases of the game.
func (s *Service) describeWorkspace(open *workspace.OpenWorkspace) string {
	loadOrder := open.LoadOrder
	lines := []string{
		fmt.Sprintf("The game: %s %s, in %s", loadOrder.Game.Name, open.Install.Version, open.Install.Folder),
		"The agent folder, for your own files: " + open.AgentFolder,
		fmt.Sprintf("The language the user reads the game in: %s", loadOrder.Languages[0]),
	}
	if app.ReadWorkspaceSetting[bool](s.config.Config(), open.ID, app.TipsSetting) {
		lines = append(lines, "The user is new to modding: explain the game's terms when you use them.")
	}

	lines = append(lines, "", "The mods, in load order:")
	for _, mod := range open.Mods {
		line := fmt.Sprintf("- %s, with the id %s, in %s", mod.Name, mod.ID, mod.Folder)
		if mod.IsExternal {
			line += ", an external mod, which is read only"
		}
		if mod.IsMissing {
			line += ", a folder that is gone"
		}
		lines = append(lines, line)
	}
	if unsaved := s.workspace.ListUnsavedTexts(); len(unsaved) > 0 {
		lines = append(lines, "", "The files with changes the user has not saved:", strings.Join(unsaved, "\n"))
	}

	var listed []string
	databasesByFolder := map[string][]string{}
	for key, database := range loadOrder.Schema.Databases {
		if database.HasFiles() {
			folder := cmp.Or(database.Folder, database.File)
			databasesByFolder[folder] = append(databasesByFolder[folder], key)
		} else if len(database.Definitions) > 0 {
			listed = append(listed, key)
		}
	}

	slices.Sort(listed)
	localizationPath := install.ToLocalizationPath(loadOrder.Game, "", loc.BaseLanguage)
	lines = append(lines, "", "The databases of what the game's own documentation lists: "+strings.Join(listed, ", "),
		"", fmt.Sprintf("A mod's English localization goes in %s, and any other language in a folder of its own beside that.",
			path.Dir(localizationPath)))
	if stages := loadOrder.Game.Stages; len(stages) > 0 {
		lines = append(lines, fmt.Sprintf("Each folder below is inside one of the folders %s. A mod's file goes in the one where "+
			"the game has its own files of that folder.", strings.Join(stages, ", ")))
	}
	lines = append(lines, "", "The folders and the databases defined in each:")
	for _, folder := range slices.Sorted(maps.Keys(databasesByFolder)) {
		slices.Sort(databasesByFolder[folder])
		lines = append(lines, fmt.Sprintf("- %s: %s", folder, strings.Join(databasesByFolder[folder], ", ")))
	}

	return strings.Join(lines, "\n")
}
