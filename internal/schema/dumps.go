package schema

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
	"paradox-modding-tools/internal/lang"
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
