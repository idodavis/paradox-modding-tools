package build

import (
	"errors"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema"
)

// dumps.go reads the files a game writes of its own documentation, and picks the dumps a schema is
// built from: the install's, a digest's of the same version, or the shipped backup.

// A DumpDefinition is one effect, trigger or event target as its dump file lists it.
type DumpDefinition struct {
	Key string

	// Database is the database of the file that lists it: schema.DumpEffects,
	// schema.DumpTriggers or schema.DumpEventTargets.
	Database string

	// Scopes are the scope types it may be written in. Target is the one it leads to, and "" where
	// the entry names none or several.
	Scopes []string
	Target string

	// Text is the rest of its entry: its sentences and its example.
	Text string

	// Path and Line are where its entry is, lines from 1. A definition of the shipped backup has
	// neither.
	Path string
	Line int

	// Prefixed is whether an event target takes a key after a colon, which the dump writes as
	// "Requires Data: yes". Wild is whether the dump writes "Wild Card: yes".
	Prefixed, Wild bool

	// Traits is what a trigger's Traits line says its value is, as yes/no, and "" for no such line.
	Traits string
}

// A ScopeType is one scope type as event_scopes.log lists it: whether triggers are checked and
// effects run in it.
type ScopeType struct {
	Triggers bool
	Effects  bool
}

// An OnAction is one on_action as on_actions.log lists it.
type OnAction struct {
	// Scope is the scope type it runs in, and "" where the dump names none.
	Scope string

	// Hardcoded is whether the game fires it from its own code.
	Hardcoded bool
}

// Dumps are what the dump files of one game version declare.
type Dumps struct {
	// Version is the game version the dumps were written for, and the empty version where it is not
	// known.
	Version game.Version

	// Definitions are the effects, triggers and event targets in the order the files list them. Two
	// files may list one key.
	Definitions []DumpDefinition

	ScopeTypes          map[string]ScopeType
	Modifiers           map[string]bool
	OnActions           map[string]OnAction
	DataTypes           map[string]schema.DataType
	CustomLocalizations map[string]bool

	// WrittenAt and OldestAt are when the newest and the oldest of the dump files were written.
	// Each is the zero time where none was read.
	WrittenAt time.Time
	OldestAt  time.Time

	// Folders are the folders the files were read from, none for the shipped backup.
	Folders []string
}

// A dumpFile is the name of a file a game writes of its own documentation.
type dumpFile string

// dumpFiles are the dump files a game writes when its console runs script_docs and
// dump_data_types, as the three games name them.
var dumpFiles = []dumpFile{
	"effects.log", "triggers.log", "event_targets.log", "modifiers.log", "on_actions.log", "event_scopes.log",
	"custom_localization.log", "data_types_common.txt", "data_types_gui.txt", "data_types_internalclausewitzgui.txt",
	"data_types_script.txt", "data_types_uncategorized.txt",
}

// definitionFiles holds the database that each dump file of effects, triggers and event targets
// fills.
var definitionFiles = map[dumpFile]string{
	"effects.log":       schema.DumpEffects,
	"triggers.log":      schema.DumpTriggers,
	"event_targets.log": schema.DumpEventTargets,
}

// ReadDumps reads the newest copy of each dump file in the folders. A file that is missing or
// cannot be read is left out, for the shipped backup to fill. It returns an error only where a
// file's time cannot be read.
func ReadDumps(folders []string) (*Dumps, error) {
	dumps := newDumps()
	for _, name := range dumpFiles {
		path, writtenAt, err := findDump(folders, name)
		if err != nil {
			return nil, err
		}

		if writtenAt.After(dumps.WrittenAt) {
			dumps.WrittenAt = writtenAt
		}

		if path == "" {
			continue
		}

		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		if dumps.OldestAt.IsZero() || writtenAt.Before(dumps.OldestAt) {
			dumps.OldestAt = writtenAt
		}

		dumps.parseFile(path, content)
		if folder := filepath.Dir(path); !slices.Contains(dumps.Folders, folder) {
			dumps.Folders = append(dumps.Folders, folder)
		}
	}

	return dumps, nil
}

// ParseDumps reads dump files, each given by its name as the bytes the game wrote. The files are
// read in the order of their names, so the same files give the same dumps. A name that is no dump
// file's is read as a data types file.
func ParseDumps(contents map[string][]byte) *Dumps {
	dumps := newDumps()
	for _, name := range slices.Sorted(maps.Keys(contents)) {
		dumps.parseFile(name, contents[name])
	}

	return dumps
}

func newDumps() *Dumps {
	return &Dumps{
		ScopeTypes: map[string]ScopeType{}, Modifiers: map[string]bool{}, OnActions: map[string]OnAction{},
		DataTypes: map[string]schema.DataType{}, CustomLocalizations: map[string]bool{},
	}
}

// findDump returns the newest copy of one dump file in the folders and when it was written, and ""
// where no folder has the file.
func findDump(folders []string, name dumpFile) (string, time.Time, error) {
	newest, newestAt := "", time.Time{}
	for _, folder := range folders {
		path := filepath.Join(folder, string(name))
		stat, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", time.Time{}, err
		case stat.ModTime().After(newestAt):
			newest, newestAt = path, stat.ModTime()
		}
	}

	return newest, newestAt, nil
}

// parseFile reads one dump file into the dumps. Its name says which dump it is, and the definitions
// it lists take the given path as their place. The games write their dumps as UTF-8, so the bytes
// are read as they are; parseSections and parseDefinitions say what becomes of a line that is not.
func (d *Dumps) parseFile(path string, content []byte) {
	text := string(content)
	name := dumpFile(filepath.Base(path))
	if database, ok := definitionFiles[name]; ok {
		d.parseDefinitions(path, text, database)

		return
	}

	switch name {
	case "modifiers.log":
		d.parseModifiers(text)

	case "on_actions.log":
		d.parseOnActions(text)

	case "event_scopes.log":
		d.parseScopeTypes(text)

	case "custom_localization.log":
		for head := range parseSections(text, true) {
			if key, ok := strings.CutSuffix(head, ":"); ok {
				d.CustomLocalizations[key] = true
			}
		}

	default:
		d.parseDataTypes(text)
	}
}

// scopeLine is a line of an entry that lists scope types, as "Supported Scopes: character,
// landed_title" does.
var scopeLine = regexp.MustCompile(`^\*{0,2}(Supported Scopes|Supported Targets|Input Scopes|Output Scopes)\*{0,2}:\s*(.*)$`)

// parseDefinitions reads the entries of effects.log, triggers.log or event_targets.log.
func (d *Dumps) parseDefinitions(path, text, database string) {
	offset, number := 0, 1
	for head, body := range parseSections(text, true) {
		if head == "Event Targets Saved from Code:" {
			continue
		}

		if start := strings.Index(text[offset:], head); start >= 0 {
			number += strings.Count(text[offset:offset+start], "\n")
			offset += start
		}

		// An entry's first line is text even where it is not UTF-8: Crusader Kings III writes a
		// dash in create_divergent_culture's as Windows-1252.
		head = files.DecodeText([]byte(head)).Text

		// A key with no sentence on its line ends in " - ", and the line's trailing space is gone,
		// as in "every_activity_type - ".
		key, first, isDescribed := strings.Cut(head, " - ")
		if !isDescribed {
			key, _ = strings.CutSuffix(head, " -")
		}

		definition := DumpDefinition{Key: strings.TrimSpace(key), Database: database, Path: path, Line: number}
		lines := []string{first}
		for _, line := range body {
			scope := scopeLine.FindStringSubmatch(line)
			switch trimmed := strings.TrimSpace(line); {
			case trimmed == "Requires Data: yes":
				definition.Prefixed = true
			case trimmed == "Global Link: yes": // left out of the text
			case trimmed == "Wild Card: yes":
				definition.Wild = true
			case strings.HasPrefix(trimmed, "Traits:"):
				definition.Traits = strings.TrimSpace(strings.TrimPrefix(trimmed, "Traits:"))
			case scope == nil:
				lines = append(lines, line)
			case scope[1] == "Supported Scopes" || scope[1] == "Input Scopes":
				definition.Scopes = splitScopes(scope[2])
			default:
				// a definition leads to a scope only where its entry names exactly one
				if targets := splitScopes(scope[2]); len(targets) == 1 {
					definition.Target = targets[0]
				}
			}
		}

		definition.Text = strings.TrimSpace(strings.Join(lines, "\n"))
		d.Definitions = append(d.Definitions, definition)
	}
}

// An entry of a dump file starts after a line of ten or more dashes, or at a Markdown heading that
// names it.
var (
	dashesLine      = regexp.MustCompile(`^-{10,}$`)
	markdownHeading = regexp.MustCompile(`^#{2,3} +(\S+)$`)
)

// parseSections yields each entry of a dump file: its first line and the lines after it. Where the
// file starts with a title of its own, the lines before the first entry are passed over.
//
// A line after the first that is not UTF-8 is left out. Victoria 3 writes whatever its memory held
// where a scripted list has no description, as under "## every_country_in_asia", and every such
// line found is not UTF-8. One that happens to be UTF-8 reads as a sentence and stays.
func parseSections(text string, hasTitle bool) iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) {
		head, body, isOpen := "", []string(nil), !hasTitle
		for line := range strings.Lines(text) {
			line = strings.TrimRight(line, " \t\r\n")
			heading := markdownHeading.FindStringSubmatch(line)
			switch {
			case dashesLine.MatchString(line) || heading != nil:
				if head != "" && !yield(head, body) {
					return
				}

				head, body, isOpen = "", nil, true
				if heading != nil {
					head = heading[1]
				}

			case !isOpen:

			case head == "":
				head = strings.TrimSpace(line)

			case !utf8.ValidString(line):

			default:
				body = append(body, line)
			}
		}

		if head != "" {
			yield(head, body)
		}
	}
}

// splitScopes returns the scope types a line lists between commas, without the words the dumps
// write for no scope, as none.
func splitScopes(text string) []string {
	return slices.DeleteFunc(splitList(text), schema.IsNoScope)
}

// splitList returns what a text lists between commas, trimmed, without empty pieces.
func splitList(text string) []string {
	var listed []string
	for piece := range strings.SplitSeq(text, ",") {
		if piece = strings.TrimSpace(piece); piece != "" {
			listed = append(listed, piece)
		}
	}

	return listed
}

// keyLine is a line that is only a key and a colon, which opens an entry in several dump files.
var keyLine = regexp.MustCompile(`^([A-Za-z0-9_$]+):$`)

// modifierLine is a line of modifiers.log that lists one modifier with its categories, as "Tag:
// stress_gain_mult, Categories: character" does.
var modifierLine = regexp.MustCompile(`^Tag:\s*([^,\s]+)(?:,\s*Categories:\s*(.*))?$`)

// parseModifiers reads modifiers.log, which writes a modifier's key after "Tag:" or alone before a
// colon.
func (d *Dumps) parseModifiers(text string) {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if modifier := modifierLine.FindStringSubmatch(line); modifier != nil {
			d.Modifiers[modifier[1]] = true
		} else if keyLine.MatchString(line) {
			d.Modifiers[strings.TrimSuffix(line, ":")] = true
		}
	}
}

// parseOnActions reads on_actions.log: for each on_action, the scope it runs in and whether the
// game fires it from its own code.
func (d *Dumps) parseOnActions(text string) {
	for head, body := range parseSections(text, true) {
		if key, ok := strings.CutSuffix(head, ":"); ok {
			pairs := parsePairs(body)
			d.OnActions[key] = OnAction{
				Scope:     strings.Join(splitScopes(pairs["Expected Scope"]), ""),
				Hardcoded: pairs["From Code"] == "Yes",
			}
		}
	}
}

// pairLine is a line of an entry written "Key: value".
var pairLine = regexp.MustCompile(`^\s*([A-Za-z ]+?):\s*(.*)$`)

// parsePairs returns the "Key: value" lines of an entry, by key.
func parsePairs(body []string) map[string]string {
	pairs := map[string]string{}
	for _, line := range body {
		if pair := pairLine.FindStringSubmatch(line); pair != nil {
			pairs[pair[1]] = strings.TrimSpace(pair[2])
		}
	}

	return pairs
}

// parseScopeTypes reads event_scopes.log: each scope type, with whether triggers are checked and
// effects run in it.
func (d *Dumps) parseScopeTypes(text string) {
	key := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		head, value, _ := strings.Cut(line, ":")
		scopeType, isYes := d.ScopeTypes[key], strings.TrimSpace(value) == schema.Yes
		switch {
		case keyLine.MatchString(line):
			key, scopeType = head, ScopeType{}
		case key == "":
			continue
		case head == "Evaluate Triggers":
			scopeType.Triggers = isYes
		case head == "Execute Effects":
			scopeType.Effects = isYes
		}

		d.ScopeTypes[key] = scopeType
	}
}

// dataFunctionLine is the first line of a data function's entry: its key and, in parentheses, its
// arguments, as "Character.GetName( Arg0 )".
var dataFunctionLine = regexp.MustCompile(`^(\S+?)\s*(?:\(\s*(.*?)\s*\))?$`)

// selfDataFunctions return the object they are called on. The dumps give their return type as
// [unregistered], so the data type they belong to is taken.
var selfDataFunctions = []string{"Self", "AccessSelf"}

// parseDataTypes reads one of the data types files. A data function belongs to the data type
// written before its dot, or to the global one. Of one listed twice, the first entry is kept.
func (d *Dumps) parseDataTypes(text string) {
	for head, body := range parseSections(text, false) {
		declared := dataFunctionLine.FindStringSubmatch(head)
		if declared == nil {
			continue
		}

		pairs := parsePairs(body)
		definitionType := pairs["Definition type"]
		owner, key := schema.GlobalDataType, declared[1]
		if !strings.HasPrefix(definitionType, "Global ") {
			owner, key, _ = strings.Cut(declared[1], ".")
		}

		dataType := d.DataTypes[owner]
		if dataType.Functions == nil {
			dataType = schema.DataType{Key: owner, Functions: map[string]schema.DataFunction{}}
		}

		returns := pairs["Return type"]
		if slices.Contains(selfDataFunctions, key) && owner != schema.GlobalDataType {
			returns = owner
		}

		if _, isListed := dataType.Functions[key]; definitionType != "Type" && key != "" && !isListed {
			dataType.Functions[key] = schema.DataFunction{
				Key: key, Returns: returns, Arguments: splitList(declared[2]), Description: pairs["Description"],
				Expansion: pairs["Macro replacement"], Promote: strings.HasSuffix(strings.ToLower(definitionType), "promote"),
			}
		}

		d.DataTypes[owner] = dataType
	}
}

// resolveDumps returns the dumps a schema of the installed version is built from, with their state.
// Where the install's own dumps are missing, or one of their files is older than the install's last
// update, the digest's of the version are taken, where there are some. The shipped backup then
// fills each part still missing.
//
// The version of dumps older than the install is not known, since the files do not say which
// version wrote them.
func resolveDumps(
	dialect *schema.Dialect, folders []string, installFolder string, version game.Version, digest *Dumps,
) (*Dumps, schema.DumpsState, error) {
	read, err := ReadDumps(folders)
	if err != nil {
		return nil, schema.DumpsState{}, err
	}

	dumps, dumpsState := *read, schema.DumpsState{WrittenAt: read.WrittenAt, Folders: read.Folders}
	if !read.WrittenAt.IsZero() {
		dumpsState.Holder = schema.DumpsInstall
		dumpsState.Stale = read.OldestAt.Before(game.ReadInstallUpdatedAt(installFolder))
		if !dumpsState.Stale {
			dumps.Version = version
		}
	}

	if digest != nil && (dumpsState.Holder == "" || dumpsState.Stale) {
		dumps, dumpsState = *digest, schema.DumpsState{Holder: schema.DumpsDigest}
	}

	backup, hasBackup := ReadShipped(dialect.ID)
	isFilled := hasBackup && dumps.fillMissing(backup)
	dumps.applyCorrections(dialect)
	if isFilled && dumpsState.Holder == "" {
		dumpsState.Holder, dumps.Version = schema.DumpsShipped, backup.Version
	}

	dumpsState.Version = dumps.Version
	dumpsState.Current = dumpsState.Holder == schema.DumpsInstall && !dumpsState.Stale ||
		dumpsState.Version.String() != "" && dumpsState.Version.IsInstalled(version)

	return &dumps, dumpsState, nil
}

// fillMissing takes from the shipped backup each part the dumps lack: the effects, the triggers and
// the event targets each on their own, and each table. It reports whether it took any.
func (d *Dumps) fillMissing(backup *Dumps) bool {
	isFilled := false
	for _, database := range definitionFiles {
		isOwn := func(definition DumpDefinition) bool { return definition.Database == database }
		if slices.ContainsFunc(d.Definitions, isOwn) {
			continue
		}

		for _, definition := range backup.Definitions {
			if isOwn(definition) {
				d.Definitions = append(d.Definitions, definition)
			}
		}

		isFilled = true
	}

	tables := []bool{
		takeMissing(&d.ScopeTypes, backup.ScopeTypes), takeMissing(&d.Modifiers, backup.Modifiers),
		takeMissing(&d.OnActions, backup.OnActions), takeMissing(&d.DataTypes, backup.DataTypes),
		takeMissing(&d.CustomLocalizations, backup.CustomLocalizations),
	}

	return isFilled || slices.Contains(tables, true)
}

// takeMissing puts the backup's map in place of an empty one of the dumps' own, and reports
// whether it did.
func takeMissing[T any](own *map[string]T, backup map[string]T) bool {
	if len(*own) > 0 {
		return false
	}

	*own = backup

	return true
}

// A dumpCorrection is a definition whose scopes in the dump go against the dump's own sentence
// about it, with the scopes and the target taken instead.
type dumpCorrection struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	Key    string
	Scopes []string
	Target string
}

// dumpCorrections are the definitions whose entries say they go through the provinces of a state,
// but list their two scopes swapped (Victoria 3's effects.log and triggers.log).
var dumpCorrections = []dumpCorrection{
	{Games: []game.ID{game.Vic3}, Key: "any_province", Scopes: []string{"state"}, Target: "province"},
	{Games: []game.ID{game.Vic3}, Key: "every_province", Scopes: []string{"state"}, Target: "province"},
	{Games: []game.ID{game.Vic3}, Key: "ordered_province", Scopes: []string{"state"}, Target: "province"},
	{Games: []game.ID{game.Vic3}, Key: "random_province", Scopes: []string{"state"}, Target: "province"},
}

// applyCorrections gives each definition with a correction for the game the correction's scopes and
// target. The definitions are copied first, since a digest's or the backup's are shared.
func (d *Dumps) applyCorrections(dialect *schema.Dialect) {
	d.Definitions = slices.Clone(d.Definitions)
	for position, definition := range d.Definitions {
		for _, correction := range dumpCorrections {
			if correction.Key == definition.Key && dialect.Matches(correction.Games) {
				d.Definitions[position].Scopes, d.Definitions[position].Target = correction.Scopes, correction.Target
			}
		}
	}
}

// dumpsLabels holds the words for where the dumps a schema reads came from, by their holder.
var dumpsLabels = map[schema.DumpsHolder]string{
	"":                  "No documentation of the game",
	schema.DumpsInstall: "The game's own documentation",
	schema.DumpsDigest:  "The Modding Co-op's copy of the game's documentation",
	schema.DumpsShipped: "PMT's copy of the game's documentation",
}

// DescribeDumps returns the words for where the dumps a schema reads came from, as the page shows
// them beside whether they are current.
func DescribeDumps(dumpsState schema.DumpsState) string {
	if dumpsState.Holder == schema.DumpsInstall && dumpsState.Stale {
		return "The game's documentation, older than the game"
	}

	return dumpsLabels[dumpsState.Holder]
}
