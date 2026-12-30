package schema

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/gob"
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

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

// DumpSymbol is one effect, trigger or event target as its dump file lists it.
type DumpSymbol struct {
	Name        string
	Declared    string
	Scopes      []string
	Target      string
	Description string
	Path        string
	Line        int
	Prefixed    bool
	Wild        bool
	Traits      string
}

// Dumps holds everything the console dump files of one game version declare.
type Dumps struct {
	Version   string `json:"version"`
	Symbols   []DumpSymbol
	Scopes    map[string]lang.ScopeType
	Modifiers map[string]bool
	OnActions map[string]lang.OnAction
	DataTypes map[string]lang.DataType
	Customs   map[string]bool
	WrittenAt time.Time
	OldestAt  time.Time
	Folders   []string
}

const (
	declaredEffect      = "effect"
	declaredTrigger     = "trigger"
	declaredEventTarget = "event target"
)

type dumpSection struct {
	declared string
	database string
	kind     lang.SymbolKind
}

var dumpSections = []dumpSection{
	{declaredEffect, lang.EffectsDatabase, lang.SymbolEffect},
	{declaredTrigger, lang.TriggersDatabase, lang.SymbolTrigger},
	{declaredEventTarget, lang.EventTargetsDatabase, lang.SymbolEventTarget},
}

var dumpFiles = []string{
	"effects.log",
	"triggers.log",
	"event_targets.log",
	"modifiers.log",
	"on_actions.log",
	"event_scopes.log",
	"custom_localization.log",
	"data_types_common.txt",
	"data_types_gui.txt",
	"data_types_internalclausewitzgui.txt",
	"data_types_script.txt",
	"data_types_uncategorized.txt",
}

var (
	titleLine       = regexp.MustCompile(`^([A-Za-z0-9_$]+):$`)
	scopeLine       = regexp.MustCompile(`^\*{0,2}(Supported Scopes|Supported Targets|Input Scopes|Output Scopes)\*{0,2}:\s*(.*)$`)
	dashesLine      = regexp.MustCompile(`^-{10,}$`)
	headingRow      = regexp.MustCompile(`^#{2,3} +(\S+)$`)
	tagLine         = regexp.MustCompile(`^Tag:\s*([^,\s]+)(?:,\s*Categories:\s*(.*))?$`)
	pairLine        = regexp.MustCompile(`^\s*([A-Za-z ]+?):\s*(.*)$`)
	signatureRegexp = regexp.MustCompile(`^(\S+?)\s*(?:\(\s*(.*?)\s*\))?$`)

	selfFunctions = []string{"Self", "AccessSelf"}
)

// FindDumpsAt returns when the newest dump file in folders was written, or the zero time if none
// exists.
func FindDumpsAt(folders []string) (time.Time, error) {
	var newest time.Time
	for _, file := range dumpFiles {
		_, fileAt, err := findDump(folders, file)
		if err != nil {
			return time.Time{}, err
		}

		if fileAt.After(newest) {
			newest = fileAt
		}
	}

	return newest, nil
}

// NewDumps returns an empty Dumps value ready for ParseFile.
func NewDumps() *Dumps {
	return &Dumps{
		Scopes:    make(map[string]lang.ScopeType),
		Modifiers: make(map[string]bool),
		OnActions: make(map[string]lang.OnAction),
		DataTypes: make(map[string]lang.DataType),
		Customs:   make(map[string]bool),
	}
}

// IsDumpFile reports whether file is a console dump file name such as effects.log or
// data_types_common.txt.
func IsDumpFile(file string) bool {
	return strings.HasSuffix(file, ".log") ||
		(strings.HasPrefix(file, "data_types_") && strings.HasSuffix(file, ".txt"))
}

// ParseDumps parses raw dump file contents by file name in sorted order.
func ParseDumps(contents map[string][]byte) *Dumps {
	dumps := NewDumps()
	for _, file := range slices.Sorted(maps.Keys(contents)) {
		dumps.ParseFile(file, contents[file])
	}

	return dumps
}

// ReadDumps reads the newest copy of each dump file across folders. Missing or unreadable files
// are omitted so the shipped backup can fill them.
func ReadDumps(folders []string) (*Dumps, error) {
	dumps := NewDumps()
	for _, file := range dumpFiles {
		path, fileAt, err := findDump(folders, file)
		if err != nil {
			return nil, err
		}

		if fileAt.After(dumps.WrittenAt) {
			dumps.WrittenAt = fileAt
		}

		if path == "" {
			continue
		}

		content, err := files.ReadContent(path)
		if err != nil {
			continue
		}

		if dumps.OldestAt.IsZero() || fileAt.Before(dumps.OldestAt) {
			dumps.OldestAt = fileAt
		}

		dumps.ParseFile(path, content)
		if dir := filepath.Dir(path); !slices.Contains(dumps.Folders, dir) {
			dumps.Folders = append(dumps.Folders, dir)
		}
	}

	return dumps, nil
}

func findDump(folders []string, file string) (string, time.Time, error) {
	newest, newestAt := "", time.Time{}
	for _, dir := range folders {
		path := filepath.Join(dir, file)
		stat, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):

		case err != nil:
			return "", time.Time{}, err

		case stat.ModTime().After(newestAt):
			newest, newestAt = path, stat.ModTime()
		}
	}

	return newest, newestAt, nil
}

// ParseFile parses one dump file's bytes into d according to its base file name.
func (d *Dumps) ParseFile(path string, content []byte) {
	text := string(content)
	switch filepath.Base(path) {
	case "effects.log":
		d.parseSymbols(path, text, declaredEffect)

	case "triggers.log":
		d.parseSymbols(path, text, declaredTrigger)

	case "event_targets.log":
		d.parseSymbols(path, text, declaredEventTarget)

	case "modifiers.log":
		d.parseModifiers(text)

	case "on_actions.log":
		maps.Copy(d.OnActions, parseOnActions(text))

	case "event_scopes.log":
		d.parseScopes(text)

	case "custom_localization.log":
		for head := range parseSections(text, true) {
			if name, ok := strings.CutSuffix(head, ":"); ok {
				d.Customs[name] = true
			}
		}

	default:
		d.parseDataTypes(text)
	}
}

func (d *Dumps) parseSymbols(path, text, declared string) {
	offset, number := 0, 1
	for head, body := range parseSections(text, true) {
		if head == "Event Targets Saved from Code:" {
			continue
		}

		if start := strings.Index(text[offset:], head); start >= 0 {
			number += strings.Count(text[offset:offset+start], "\n")
			offset += start
		}

		// Crusader Kings III writes a Windows-1252 dash in create_divergent_culture's header.
		head = files.DecodeText([]byte(head)).Text
		title, first, described := strings.Cut(head, " - ")
		if !described {
			title, _ = strings.CutSuffix(head, " -")
		}

		sym := DumpSymbol{
			Name:     strings.TrimSpace(title),
			Declared: declared,
			Path:     path,
			Line:     number,
		}
		lines := []string{first}
		for _, line := range body {
			lines = applySymbolLine(&sym, line, lines)
		}

		sym.Description = strings.TrimSpace(strings.Join(lines, "\n"))
		d.Symbols = append(d.Symbols, sym)
	}
}

func applySymbolLine(sym *DumpSymbol, line string, lines []string) []string {
	scope := scopeLine.FindStringSubmatch(line)
	switch trimmed := strings.TrimSpace(line); {
	case trimmed == "Requires Data: yes":
		sym.Prefixed = true

	case trimmed == "Global Link: yes":

	case trimmed == "Wild Card: yes":
		sym.Wild = true

	case strings.HasPrefix(trimmed, "Traits:"):
		sym.Traits = strings.TrimSpace(strings.TrimPrefix(trimmed, "Traits:"))

	case scope == nil:
		lines = append(lines, line)

	case scope[1] == "Supported Scopes" || scope[1] == "Input Scopes":
		sym.Scopes = splitScopes(scope[2])

	default:
		if targets := splitScopes(scope[2]); len(targets) == 1 {
			sym.Target = targets[0]
		}
	}

	return lines
}

func parseSections(text string, hasTitle bool) iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) {
		head, body, isOpen := "", []string(nil), !hasTitle
		for line := range strings.Lines(text) {
			line = strings.TrimRight(line, " \t\r\n")
			heading := headingRow.FindStringSubmatch(line)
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

func splitScopes(text string) []string {
	return slices.DeleteFunc(splitList(text), func(scope string) bool {
		return slices.Contains(lang.NoScope, scope)
	})
}

func splitList(text string) []string {
	var parts []string
	for part := range strings.SplitSeq(text, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}

	return parts
}

func (d *Dumps) parseModifiers(text string) {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if tag := tagLine.FindStringSubmatch(line); tag != nil {
			d.Modifiers[tag[1]] = true
		} else if titleLine.MatchString(line) {
			d.Modifiers[strings.TrimSuffix(line, ":")] = true
		}
	}
}

func parseOnActions(text string) map[string]lang.OnAction {
	actions := make(map[string]lang.OnAction)
	for head, body := range parseSections(text, true) {
		if name, ok := strings.CutSuffix(head, ":"); ok {
			pairs := parsePairs(body)
			actions[name] = lang.OnAction{
				Scope:     strings.Join(splitScopes(pairs["Expected Scope"]), ""),
				Hardcoded: pairs["From Code"] == "Yes",
			}
		}
	}

	return actions
}

func parsePairs(body []string) map[string]string {
	pairs := make(map[string]string)
	for _, line := range body {
		if pair := pairLine.FindStringSubmatch(line); pair != nil {
			pairs[pair[1]] = strings.TrimSpace(pair[2])
		}
	}

	return pairs
}

func (d *Dumps) parseScopes(text string) {
	title := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		key, value, _ := strings.Cut(line, ":")
		scope, isYes := d.Scopes[title], strings.TrimSpace(value) == lang.Yes
		switch {
		case titleLine.MatchString(line):
			title, scope = key, lang.ScopeType{}

		case title == "":
			continue

		case key == "Evaluate Triggers":
			scope.Triggers = isYes

		case key == "Execute Effects":
			scope.Effects = isYes
		}

		d.Scopes[title] = scope
	}
}

func (d *Dumps) parseDataTypes(text string) {
	for head, body := range parseSections(text, false) {
		parts := signatureRegexp.FindStringSubmatch(head)
		if parts == nil {
			continue
		}

		pairs := parsePairs(body)
		definition := pairs["Definition type"]
		owner, label := lang.GlobalType, parts[1]
		if !strings.HasPrefix(definition, "Global ") {
			owner, label, _ = strings.Cut(parts[1], ".")
		}

		dataType := d.DataTypes[owner]
		if dataType.Functions == nil {
			dataType = lang.DataType{Name: owner, Functions: make(map[string]lang.DataFunction)}
		}

		returns := pairs["Return type"]
		if slices.Contains(selfFunctions, label) && owner != lang.GlobalType {
			returns = owner
		}

		if _, exists := dataType.Functions[label]; definition != "Type" && label != "" && !exists {
			dataType.Functions[label] = lang.DataFunction{
				Name:        label,
				Returns:     returns,
				Arguments:   splitList(parts[2]),
				Description: pairs["Description"],
				Expansion:   pairs["Macro replacement"],
				Promote:     strings.HasSuffix(strings.ToLower(definition), "promote"),
			}
		}

		d.DataTypes[owner] = dataType
	}
}

func (d *Dumps) resolveMissing(backup *Dumps) bool {
	missing := false
	for _, section := range dumpSections {
		declares := func(sym DumpSymbol) bool { return sym.Declared == section.declared }
		if slices.ContainsFunc(d.Symbols, declares) {
			continue
		}

		for _, sym := range backup.Symbols {
			if declares(sym) {
				d.Symbols = append(d.Symbols, sym)
			}
		}

		missing = true
	}

	tables := []bool{
		takeMissing(&d.Scopes, backup.Scopes),
		takeMissing(&d.Modifiers, backup.Modifiers),
		takeMissing(&d.OnActions, backup.OnActions),
		takeMissing(&d.DataTypes, backup.DataTypes),
		takeMissing(&d.Customs, backup.Customs),
	}

	return missing || slices.Contains(tables, true)
}

func takeMissing[T any](table *map[string]T, backup map[string]T) bool {
	if len(*table) > 0 {
		return false
	}

	*table = backup

	return true
}

//go:embed shipped/*.gob
var shipped embed.FS

// LoadShipped returns the embedded dump backup for gameID, or false if none is shipped or
// decoding fails.
func LoadShipped(gameID string) (*Dumps, bool) {
	data, err := shipped.ReadFile("shipped/" + gameID + ".gob")
	if err != nil {
		return nil, false
	}

	dumps := &Dumps{}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(dumps); err != nil {
		return nil, false
	}

	return dumps, true
}

const (
	originNone    = "none"
	originInstall = "install"
	originDigest  = "digest"
	originShipped = "shipped"
	dumpIterates  = "Iterate through"
)

var (
	dumpSource = facts.Source{Kind: facts.SourceDumps, Certainty: facts.CertaintyCertain}

	sharedSymbolWords = []string{
		"switch",
		"assert_if",
		"assert_read",
		"debug_log",
		"save_temporary_scope_value_as",
		"save_temporary_opinion_value_as",
	}

	exampleTokenRegexp     = regexp.MustCompile(`[{}]|[<>!=?]=|<[^<>\n]*>|\[[^\[\]\n]*\]|[=<>]|[^\s{}=<>\[\]]+`)
	exampleCommentRegexp   = regexp.MustCompile(`#[^\n]*`)
	exampleOperators       = []string{"=", "==", "!=", "<", ">", "<=", ">=", "?="}
	exampleLineRegexp      = regexp.MustCompile(`^\s*\S+\s*=\s*\{`)
	describedLineRegexp    = regexp.MustCompile(`\}\s+-\s+\S`)
	comparisonTraitsRegexp = regexp.MustCompile(`^<, <=, =, (?:!=, )?>, >=( valid date)?$`)
	classTraitsRegexp      = regexp.MustCompile(`^class (C\w+) key$`)
	targetTraitsRegexp     = regexp.MustCompile(`^(\w+) (?:scope|target)(?: \w+ scope)?$`)
	tagTraitsRegexp        = regexp.MustCompile(`^\w+ (?:tag|id)/(\w+) scope$`)
	enumTraitsRegexp       = regexp.MustCompile(`^(?:Valid [\w ]+: )?(.+, .+)$`)
)

func (b *builder) buildDumps(
	gameID string, dumpDirs []string, digest *Dumps, installPath, version string,
) (*Dumps, error) {
	dumps, err := ReadDumps(dumpDirs)
	if err != nil {
		return nil, err
	}

	state := lang.SourceState{Origin: originNone, WrittenAt: dumps.WrittenAt, Folders: dumps.Folders}
	if !dumps.WrittenAt.IsZero() {
		state.Origin = originInstall
		state.Stale = dumps.OldestAt.Before(game.ReadInstallUpdatedAt(installPath))
		if !state.Stale {
			dumps.Version = version
		}
	}

	if digest != nil && (state.Origin == originNone || state.Stale) {
		dumps, state = digest, lang.SourceState{Origin: originDigest}
	}

	backup, hasBackup := LoadShipped(gameID)
	isFilled := hasBackup && dumps.resolveMissing(backup)
	if isFilled && state.Origin == originNone {
		state.Origin = originShipped
		dumps.Version = backup.Version
	}

	state.Version = dumps.Version
	state.Current = !state.Stale && (state.Origin == originInstall ||
		(state.Version != "" && game.IsInstalled(state.Version, version)))
	state.Label = describeDumpsState(state)
	b.Dumps = state
	b.Customs, b.DataTypes = dumps.Customs, dumps.DataTypes

	b.buildDumpTypes(dumps)
	b.buildDumpSymbols(dumps.Symbols)
	b.mergeConstructDescriptions()
	b.buildFamilies()

	for _, db := range b.Databases {
		db.Keys = slices.Sorted(maps.Keys(db.Symbols))
	}

	if state.Origin != originInstall || state.Stale {
		return nil, nil
	}

	return dumps, nil
}

func describeDumpsState(state lang.SourceState) string {
	key := state.Origin
	if state.Stale {
		key = "older"
	}

	row, _ := facts.LookupLabel("dumps_state." + key)

	return row.Label
}

func (b *builder) buildDumpTypes(dumps *Dumps) {
	types := b.Databases[lang.ScopeTypesDatabase]
	for key, scope := range dumps.Scopes {
		types.Symbols[key] = &lang.Symbol{
			Database: types.Name,
			Key:      key,
			Kind:     lang.SymbolScopeType,
			Runs:     scope.Triggers || scope.Effects,
			Source:   dumpSource,
		}
	}

	modsDB := b.Databases[lang.ModifiersDatabase]
	for key := range dumps.Modifiers {
		modsDB.Symbols[key] = &lang.Symbol{
			Database: lang.ModifiersDatabase,
			Key:      key,
			Kind:     lang.SymbolModifier,
			Source:   dumpSource,
		}
	}

	actions := b.Databases[b.OnActions]
	if actions == nil {
		return
	}

	if actions.Symbols == nil {
		actions.Symbols = make(map[string]*lang.Symbol)
	}

	for key, action := range dumps.OnActions {
		actions.Symbols[key] = &lang.Symbol{
			Database:  actions.Name,
			Key:       key,
			Kind:      lang.SymbolOnAction,
			Target:    action.Scope,
			Hardcoded: action.Hardcoded,
			Source:    dumpSource,
		}
	}
}

func (b *builder) buildDumpSymbols(dumps []DumpSymbol) {
	for _, dump := range dumps {
		idx := slices.IndexFunc(dumpSections, func(sec dumpSection) bool {
			return sec.declared == dump.Declared
		})
		if idx < 0 {
			continue
		}

		sec := dumpSections[idx]
		key := dump.Name
		if dump.Declared == declaredEventTarget && dump.Prefixed {
			key += ":"
		}

		owner := b.Databases[sec.database]
		existing := owner.Symbols[key]
		fromFacts := existing != nil && existing.Source.Kind == facts.SourceFacts
		isRepeat := existing != nil && (!fromFacts || existing.Path != "")
		if existing == nil {
			existing = &lang.Symbol{
				Database: owner.Name,
				Key:      key,
				Kind:     sec.kind,
				Path:     dump.Path,
				Line:     dump.Line,
				Source:   dumpSource,
			}
			owner.Symbols[key] = existing
		} else if existing.Path == "" {
			existing.Path, existing.Line = dump.Path, dump.Line
		}

		b.populateDumpSymbol(existing, dump, fromFacts, isRepeat)
		if traitField, ok := b.resolveTraits(dump.Traits); ok {
			ensureSymbolField(existing, dumpSource).Merge(traitField)
		}

		b.resolveTitleValue(existing, dump)
	}

	for _, key := range sharedSymbolWords {
		eff := b.LookupSymbol(lang.EffectsDatabase, key)
		trg := b.LookupSymbol(lang.TriggersDatabase, key)
		if eff == nil || trg == nil {
			continue
		}

		shared := uniteSymbolFields(eff, trg)
		eff.Field, trg.Field = shared, shared
	}
}

func (b *builder) populateDumpSymbol(
	sym *lang.Symbol, dump DumpSymbol, fromFacts, isRepeat bool,
) {
	prose, example := splitExample(dump.Description)
	switch {
	case fromFacts:
		parsed, argKey := b.parseArguments(dump.Name, prose, example)
		sym.ArgumentKey = cmp.Or(sym.ArgumentKey, argKey)
		if parsed != nil {
			ensureSymbolField(sym, sym.Source).Merge(parsed)
		}

	case !isRepeat:
		sym.Field, sym.ArgumentKey = b.parseArguments(dump.Name, prose, example)
	}

	switch {
	case !isRepeat && fromFacts && len(sym.Scopes) > 0:

	case !isRepeat:
		sym.Scopes = slices.Clone(dump.Scopes)

	case len(dump.Scopes) == 0 || len(sym.Scopes) == 0:
		sym.Scopes = nil

	default:
		sym.Scopes = slices.Compact(slices.Sorted(slices.Values(slices.Concat(sym.Scopes, dump.Scopes))))
	}

	if !fromFacts || sym.Target == "" {
		sym.Target = cmp.Or(sym.Target, dump.Target)
	}

	desc, _, _ := strings.Cut(strings.TrimSpace(prose), "\n")
	desc = strings.TrimSpace(desc)
	sym.Description = cmp.Or(sym.Description, desc)
	sym.Example = cmp.Or(sym.Example, example)
	if dump.Declared == declaredEventTarget {
		sym.Wild = sym.Wild || dump.Wild
		sym.Prefixed = sym.Prefixed || dump.Prefixed
	}

	sym.Iterates = sym.Iterates || (strings.HasPrefix(desc, dumpIterates) && sym.Target == "")
}

func (b *builder) mergeConstructDescriptions() {
	for _, construct := range b.Constructs {
		if construct.Description != "" {
			continue
		}

		lower := strings.ToLower(construct.Key)
		for _, dbName := range lang.SymbolDatabases {
			if sym := b.LookupSymbol(dbName, lower); sym != nil && sym.Description != "" {
				construct.Description = sym.Description
				construct.Example = cmp.Or(construct.Example, sym.Example)

				break
			}
		}
	}
}

func splitExample(description string) (string, string) {
	lines := strings.Split(description, "\n")
	cut := slices.IndexFunc(lines, func(line string) bool {
		return exampleLineRegexp.MatchString(line) && !describedLineRegexp.MatchString(line)
	})
	if cut < 0 {
		return description, ""
	}

	return strings.Join(lines[:cut], "\n"), indentExample(lines[cut:])
}

func indentExample(lines []string) string {
	blocks := countBlocks(lines)
	var laid []string
	depth := 0
	for pos, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			laid = append(laid, "")

			continue
		}

		code, opened := trimComment(line), blocks[pos]
		leading := len(code) - len(strings.TrimLeft(code, "}"))
		isClosing := opened < 0 && leading == 0 && strings.HasSuffix(line, "}")
		if isClosing {
			line, opened = strings.TrimSpace(strings.TrimSuffix(line, "}")), opened+1
		}

		laid = append(laid, strings.Repeat("\t", max(0, depth-leading))+line)
		depth = max(0, depth+opened)
		if isClosing {
			depth = max(0, depth-1)
			laid = append(laid, strings.Repeat("\t", depth)+"}")
		}
	}

	return strings.Join(laid, "\n")
}

func countBlocks(lines []string) []int {
	blocks := make([]int, len(lines))
	var open []int
	for pos, line := range lines {
		code := trimComment(line)
		blocks[pos] = strings.Count(code, "{") - strings.Count(code, "}")
		for range max(0, blocks[pos]) {
			open = append(open, pos)
		}

		open = open[:max(0, len(open)+min(0, blocks[pos]))]
	}

	for _, pos := range open {
		if !strings.HasSuffix(trimComment(lines[pos]), "{") {
			blocks[pos]--
		}
	}

	return blocks
}

func trimComment(line string) string {
	code, _, _ := strings.Cut(line, "#")

	return strings.TrimSpace(code)
}

func (b *builder) parseArguments(title, prose, example string) (*lang.Spec, string) {
	arguments, first := &lang.Spec{Source: dumpSource}, ""
	prose = exampleCommentRegexp.ReplaceAllString(prose, "")
	example = exampleCommentRegexp.ReplaceAllString(example, "")
	lines := strings.Split(prose, "\n")

	for pos, line := range lines {
		tokens := exampleTokenRegexp.FindAllString(line, -1)
		opens := len(tokens) == 2 && pos+1 < len(lines) &&
			strings.HasPrefix(strings.TrimSpace(lines[pos+1]), "{")
		if len(tokens) > 1 && tokens[0] != title &&
			jomini.Classify(tokens[0]).IsIdentifier() && tokens[1] == "=" && !opens {
			b.parseExampleStatement(tokens, 0, arguments, false)
		}
	}

	tokens := exampleTokenRegexp.FindAllString(prose+"\n"+example, -1)
	for pos := 0; pos+2 < len(tokens); pos++ {
		if tokens[pos] == title && tokens[pos+1] == "=" && tokens[pos+2] == "{" {
			start := pos + 3
			if first == "" && start+1 < len(tokens) &&
				jomini.Classify(tokens[start]).IsIdentifier() &&
				slices.Contains(exampleOperators, tokens[start+1]) {
				first = tokens[start]
			}

			pos = b.parseExampleBlock(tokens, start, arguments) - 1
		}
	}

	if len(arguments.Fields) == 0 && arguments.Shape == "" {
		return nil, ""
	}

	return arguments, first
}

func (b *builder) parseExampleStatement(
	tokens []string, cursor int, field *lang.Spec, optional bool,
) int {
	if cursor+1 >= len(tokens) || !slices.Contains(exampleOperators, tokens[cursor+1]) {
		return cursor + 1
	}

	hasValue := cursor+2 < len(tokens) && tokens[cursor+2] != "}"
	next := cursor + 2
	for part := range strings.SplitSeq(tokens[cursor], "/") {
		argument := &lang.Spec{Source: dumpSource}
		if jomini.Classify(part).IsIdentifier() {
			argument = field.BuildChild(part, dumpSource)
		}

		if optional && argument.Required == "" {
			argument.Required = lang.RequirementOptional
		}

		if hasValue {
			next = b.parseExampleValue(tokens, cursor+2, argument)
		}
	}

	return next
}

func (b *builder) parseExampleValue(tokens []string, cursor int, argument *lang.Spec) int {
	value := tokens[cursor]
	term := strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
	docField := docWordSpecs[lang.ToPhrase(term)]
	switch {
	case value == "{":
		return b.parseExampleBlock(tokens, cursor+1, argument)

	case strings.ContainsAny(value[:1], "<[") && strings.Contains(value, "|"):
		b.applyEnumWords(argument, strings.Split(strings.Trim(value, "<>[]"), "|"), dumpSource)

	case docField != nil && len(term) > 1:
		b.applyDocType(argument, term, dumpSource)

	case value[0] == '<':
		if resolved, ok := b.resolvePlaceholder(term); ok {
			argument.Merge(resolved)
		}
	}

	return cursor + 1
}

func (b *builder) parseExampleBlock(tokens []string, cursor int, field *lang.Spec) int {
	for cursor < len(tokens) && tokens[cursor] != "}" {
		token := tokens[cursor]
		switch {
		case token == "{":
			cursor = b.parseExampleBlock(tokens, cursor+1, &lang.Spec{Source: dumpSource})

		case (token[0] == '<' || token[0] == '[') && strings.Contains(token, "="):
			inner := exampleTokenRegexp.FindAllString(token[1:len(token)-1], -1)
			b.parseExampleStatement(inner, 0, field, true)
			cursor++

		case token[0] == '<':
			if shape, ok := findPlaceholderShape(token[1:]); ok && field.Shape == "" {
				field.Shape = shape
			}

			cursor++

		default:
			cursor = b.parseExampleStatement(tokens, cursor, field, false)
		}
	}

	return cursor + 1
}

func findPlaceholderShape(placeholder string) (lang.Shape, bool) {
	raw := strings.TrimSuffix(placeholder, ">")
	raw = raw[strings.LastIndex(raw, "_")+1:]
	if !strings.HasSuffix(raw, "s") {
		raw += "s"
	}

	shape := lang.Shape(raw)
	switch shape {
	case lang.ShapeFields, lang.ShapeTriggers, lang.ShapeEffects, lang.ShapeModifiers,
		lang.ShapeFormula, lang.ShapeWeight, lang.ShapeChoice, lang.ShapeWidgets:
		return shape, true
	default:
		return "", false
	}
}

func (b *builder) resolvePlaceholder(term string) (*lang.Spec, bool) {
	words := strings.Fields(lang.ToPhrase(term))
	if len(words) == 0 {
		return nil, false
	}

	last, stem := words[len(words)-1], strings.Join(words[:len(words)-1], " ")
	if last == "key" || last == "name" {
		database, ok := b.ResolveTypeDatabase(stem)
		if !ok {
			return nil, false
		}

		return &lang.Spec{
			Source:    dumpSource,
			ValueKind: lang.ValueReference,
			Database:  database,
		}, true
	}

	if last != "scope" && last != "target" {
		stem = strings.Join(words, " ")
	}

	scope := strings.ReplaceAll(stem, " ", "_")
	if !b.IsScope(scope) {
		return nil, false
	}

	database, _ := b.ResolveTypeDatabase(scope)

	return &lang.Spec{
		Source:    dumpSource,
		ValueKind: lang.ValueScope,
		Scopes:    []string{scope},
		Database:  database,
	}, true
}

func (b *builder) resolveTraits(traits string) (*lang.Spec, bool) {
	comparison := comparisonTraitsRegexp.FindStringSubmatch(traits)
	class := classTraitsRegexp.FindStringSubmatch(traits)
	target := targetTraitsRegexp.FindStringSubmatch(traits)
	tag := tagTraitsRegexp.FindStringSubmatch(traits)
	list := enumTraitsRegexp.FindStringSubmatch(traits)

	switch {
	case comparison != nil && comparison[1] != "":
		return &lang.Spec{Source: dumpSource, ValueKind: lang.ValueDate}, true

	case comparison != nil:
		return &lang.Spec{
			Source:            dumpSource,
			ValueKind:         lang.ValueNumber,
			TakesScriptValues: true,
		}, true

	case traits == "yes/no":
		return &lang.Spec{Source: dumpSource, ValueKind: lang.ValueBool}, true

	case class != nil:
		stem := strings.TrimPrefix(class[1], "C")
		database, ok := b.ResolveTypeDatabase(stem)
		if !ok {
			return nil, false
		}

		return &lang.Spec{
			Source:    dumpSource,
			ValueKind: lang.ValueReference,
			Database:  database,
		}, true

	case target != nil:
		return &lang.Spec{
			Source:    dumpSource,
			ValueKind: lang.ValueScope,
			Scopes:    []string{target[1]},
		}, true

	case tag != nil:
		database, _ := b.ResolveTypeDatabase(tag[1])

		return &lang.Spec{
			Source:    dumpSource,
			ValueKind: lang.ValueScope,
			Scopes:    []string{tag[1]},
			Database:  database,
		}, true

	case list != nil:
		words := splitList(list[1])
		words[len(words)-1] = strings.TrimPrefix(words[len(words)-1], "and ")

		return &lang.Spec{
			Source:    dumpSource,
			ValueKind: lang.ValueEnum,
			Enum:      words,
		}, true
	}

	return nil, false
}

func ensureSymbolField(sym *lang.Symbol, src facts.Source) *lang.Spec {
	if sym.Field == nil {
		sym.Field = &lang.Spec{Source: src}
	}

	return sym.Field
}

func (b *builder) resolveTitleValue(sym *lang.Symbol, dump DumpSymbol) {
	hasKeys := sym.Field != nil && len(sym.Field.Fields) > 0
	cleaned := exampleCommentRegexp.ReplaceAllString(dump.Description, "")
	for line := range strings.SplitSeq(cleaned, "\n") {
		tokens := exampleTokenRegexp.FindAllString(line, -1)
		if len(tokens) < 3 || tokens[0] != dump.Name ||
			!slices.Contains(exampleOperators, tokens[1]) || tokens[2] == "{" {
			continue
		}

		val := &lang.Spec{Source: dumpSource}
		b.parseExampleValue(tokens, 2, val)
		if hasKeys && val.Shape != "" {
			valDB := val.Shape.ValuesDatabase()
			val.Shape, val.ValueKind, val.Database = "", "", ""
			if valDB != "" {
				val.ValueKind = lang.ValueReference
				val.Database = valDB
			}
		}

		if !val.HasValue() {
			continue
		}

		ensureSymbolField(sym, dumpSource).Merge(val)

		return
	}
}

func (b *builder) buildFamilies() {
	families := make(map[string][]*lang.Spec)
	for _, dbName := range lang.SymbolDatabases {
		db := b.Databases[dbName]
		for _, name := range slices.Sorted(maps.Keys(db.Symbols)) {
			iterator, base, ok := b.MatchIterator(name)
			if !ok {
				continue
			}

			sym := db.Symbols[name]
			if iterator.Field != nil {
				ensureSymbolField(sym, dumpSource).Merge(iterator.Field)
			}

			if sym.Field != nil {
				families[base] = append(families[base], sym.Field)
			}
		}
	}

	for _, members := range families {
		if len(members) < 2 {
			continue
		}

		// They share one map, so what is counted in one holds for all.
		united := uniteFields(members)
		for _, member := range members {
			member.Fields = united.Fields
		}
	}
}

func (b *builder) buildUnions() {
	effects := b.Databases[lang.EffectsDatabase].Symbols
	triggers := b.Databases[lang.TriggersDatabase].Symbols
	for key, eff := range effects {
		trg := triggers[key]
		if trg == nil || slices.Contains(sharedSymbolWords, key) {
			continue
		}

		union := uniteSymbolFields(eff, trg)
		eff.Union, trg.Union = union, union
	}
}

func uniteSymbolFields(eff, trg *lang.Symbol) *lang.Spec {
	var fields []*lang.Spec
	if eff.Field != nil {
		fields = append(fields, eff.Field)
	}

	if trg.Field != nil {
		fields = append(fields, trg.Field)
	}

	united := uniteFields(fields)
	keepSharedShapes(united, fields)

	return united
}

func uniteFields(fields []*lang.Spec) *lang.Spec {
	united := &lang.Spec{}
	members := make(map[string][]*lang.Spec)
	for _, field := range fields {
		if field == nil {
			continue
		}

		shallow := *field
		shallow.Fields = nil
		united.Merge(&shallow)
		for key, child := range field.Fields {
			members[key] = append(members[key], child)
		}
	}

	for key, children := range members {
		if united.Fields == nil {
			united.Fields = make(map[string]*lang.Spec, len(members))
		}

		united.Fields[key] = uniteFields(children)
	}

	return united
}

func keepSharedShapes(united *lang.Spec, fields []*lang.Spec) {
	takesBoth := united.Shape.TakesDatabase(lang.EffectsDatabase, false) &&
		united.Shape.TakesDatabase(lang.TriggersDatabase, false)
	if slices.ContainsFunc(fields, func(field *lang.Spec) bool {
		return field.Shape != united.Shape && (field.Shape != "" || !takesBoth)
	}) {
		united.Shape = ""
	}

	for key, child := range united.Fields {
		var children []*lang.Spec
		for _, field := range fields {
			if field.Fields[key] != nil {
				children = append(children, field.Fields[key])
			}
		}

		keepSharedShapes(child, children)
	}
}
