package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A Tool is one of PMT's tools, as an agent and Settings are told of it.
type Tool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`

	// IsReadOnly is whether it changes nothing, so that an agent may call it without asking.
	IsReadOnly bool `json:"isReadOnly"`

	// add gives the tool to a server. What the tool takes is read from the type of its method's
	// request.
	add func(service *Service, server *sdk.Server, described *sdk.Tool)
}

// tools are the tools in the order an agent is given them: the guide, what the user is looking at,
// what reads files, what answers for definitions, what asks the game and PMT, and what changes
// files.
var tools = []Tool{
	{
		Name:  "read_guide",
		Title: "Read PMT's guide",
		Description: "Reads one topic of PMT's guide: how to make a change with PMT, which copy of a definition the " +
			"game uses in each folder, the open workspace with its mods and folders, or PMT's pages.",
		IsReadOnly: true,
		add:        answer((*Service).readGuide),
	},
	{
		Name:  "describe_view",
		Title: "See what the user is looking at",
		Description: "Says which page of PMT the user is looking at, by its address, and the file or the text that page " +
			"offers a prompt.",
		IsReadOnly: true,
		add:        answer((*Service).describeView),
	},
	{
		Name:  "read_file",
		Title: "Read a file",
		Description: "Reads a text file of the mods, the game or the agent folder as it is now, with the changes the " +
			"user has not saved. Says first where the file is and whether the game reads it, then gives its text.",
		IsReadOnly: true,
		add:        answer((*Service).readFile),
	},
	{
		Name:  "judge_file",
		Title: "Find the problems of a file",
		Description: "Lists what PMT's checks find wrong in a file of a mod, as the editor shows it, or in a text you " +
			"would write there.",
		IsReadOnly: true,
		add:        answer((*Service).judgeFile),
	},
	{
		Name:  "list_folder",
		Title: "List a folder",
		Description: "Lists what a folder of the mods, the game or the agent folder holds, its folders first, each " +
			"with a slash after it.",
		IsReadOnly: true,
		add:        answer((*Service).listFolder),
	},
	{
		Name:  "find_files",
		Title: "Find files by name",
		Description: "Finds the files of the mods and the game whose path fits a search, the best first. Words may " +
			"stand in any order.",
		IsReadOnly: true,
		add:        answer((*Service).findFiles),
	},
	{
		Name:  "list_copies",
		Title: "List the copies of a file",
		Description: "Lists the files of the game and the mods at one path, with the one the game reads and why it " +
			"reads none of the others.",
		IsReadOnly: true,
		add:        answer((*Service).listCopies),
	},
	{
		Name:        "view_image",
		Title:       "Look at an image",
		Description: "Shows a DDS, TGA, PNG or JPEG file of the mods or the game as a picture.",
		IsReadOnly:  true,
		add:         (*Service).addViewImage,
	},
	{
		Name:  "lookup_definition",
		Title: "Look up a definition",
		Description: "Says what a definition is, in which files the mods and the game define it, and which copy the " +
			"game uses and why. Takes a place in a file where its key is written, or a database and a key. An effect, " +
			"a trigger or an event target is a definition too, with the scopes it works in.",
		IsReadOnly: true,
		add:        answer((*Service).lookupDefinition),
	},
	{
		Name:  "list_references",
		Title: "Find where a definition is used",
		Description: "Lists every place that refers to a definition, those in the mods first. Takes what " +
			"lookup_definition takes.",
		IsReadOnly: true,
		add:        answer((*Service).listReferences),
	},
	{
		Name:  "list_definitions",
		Title: "List what a file defines",
		Description: "Lists what a file defines, each with its line and its database, and what is defined inside " +
			"another below it, or the keys of a localization file.",
		IsReadOnly: true,
		add:        answer((*Service).listDefinitions),
	},
	{
		Name:  "find_definitions",
		Title: "Find definitions by key",
		Description: "Finds the definitions of the mods and the game whose key fits a search, the best first, each " +
			"with its database, its title and its file. Finds effects, triggers and event targets too.",
		IsReadOnly: true,
		add:        answer((*Service).findDefinitions),
	},
	{
		Name:        "list_checks",
		Title:       "List PMT's checks",
		Description: "Lists the checks PMT makes of a mod: what each looks for, how bad it is and how to fix it.",
		IsReadOnly:  true,
		add:         answer((*Service).listChecks),
	},
	{
		Name:        "list_dlc",
		Title:       "List the game's DLC",
		Description: "Lists the DLC the game is installed with, each by the name has_dlc takes.",
		IsReadOnly:  true,
		add:         answer((*Service).listDLC),
	},
	{
		Name:  "resolve_coat",
		Title: "Read a coat of arms as it is drawn",
		Description: "Gives a coat of arms as PMT draws it, as JSON: its pattern and its emblems layer by layer, with " +
			"each texture, color and instance worked out.",
		IsReadOnly: true,
		add:        answer((*Service).resolveCoat),
	},
	{
		Name:        "launch_game",
		Title:       "Start the game",
		Description: "Starts the workspace's game in debug mode. Call it only when the user asks for it.",
		add:         answer((*Service).launchGame),
	},
	{
		Name:  "show",
		Title: "Show a page",
		Description: "Brings a page of PMT to the front for the user, by its address. It changes what the user sees, so " +
			"call it only to show them what they asked for or what you made.",
		add: answer((*Service).show),
	},
	{
		Name:  "apply_edit",
		Title: "Replace a definition",
		Description: "Replaces one definition of a file of the user's mods, or one key of a localization file, with new " +
			"text. Without a token it says what would change and gives a token. Call it again with that to make the " +
			"change.",
		add: answer((*Service).applyEdit),
	},
	{
		Name:  "apply_fix",
		Title: "Apply PMT's fix",
		Description: "Lists the fixes PMT has for the problems of a file, or with a line says what the fix there would " +
			"change and gives a token. Call it again with that to make the change.",
		add: answer((*Service).applyFix),
	},
	{
		Name:  "write_missing_texts",
		Title: "Write a mod's missing localization",
		Description: "Adds to a mod the localization keys it has in English and lacks in another language, each with its " +
			"English text for you to translate. Without a token it says what would change and gives a token. Call it " +
			"again with that to make the change.",
		add: answer((*Service).writeMissingTexts),
	},
}

// ListTools returns the tools, in the order an agent is given them.
func (s *Service) ListTools() []Tool { return slices.Clone(tools) }

// answer returns what adds a tool that a method answers in words.
func answer[Request any](
	method func(service *Service, request Request) (string, error),
) func(service *Service, server *sdk.Server, described *sdk.Tool) {
	return func(service *Service, server *sdk.Server, described *sdk.Tool) {
		sdk.AddTool(server, described, func(_ context.Context, _ *sdk.CallToolRequest, request Request) (
			*sdk.CallToolResult, any, error,
		) {
			words, err := method(service, request)
			if err != nil {
				return nil, nil, err
			}

			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: words}}}, nil, nil
		})
	}
}

// resolveLimit returns how many lines an answer may have, given the limit of a request, which is
// below 1 where the agent left it out.
func resolveLimit(limit int) int {
	const defaultLimit = 50

	if limit < 1 {
		return defaultLimit
	}

	return limit
}

// joinLines returns the lines of an answer up to a limit, and after them how many there are.
func joinLines(lines []string, limit int) string {
	if len(lines) <= limit {
		return strings.Join(lines, "\n")
	}

	return strings.Join(lines[:limit], "\n") +
		fmt.Sprintf("\nThese are %d of %d. Give a higher limit to see more.", limit, len(lines))
}
