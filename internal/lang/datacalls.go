package lang

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
)

// GlobalType is the default root data type for localization and GUI data calls.
const GlobalType = "Global"

// AnyScopeType is the Scope data type whose getters transition to concrete scope data types.
const AnyScopeType = "Scope"

const (
	dumpUnnamed   = "[unregistered]"
	topScopeType  = "TopScope"
	conceptFormat = "E"
	showPrefix    = "Show"
	showEnding    = "Name"
)

// Gendered lists the paired gendered words used in localization data function names such as
// GetHerHis or GetWomanMan.
var Gendered = []string{
	"she", "he", "her", "his", "him", "hers", "herself", "himself", "woman", "man", "women", "men",
	"lady", "lord", "mother", "father", "wife", "husband", "daughter", "son", "sister", "brother",
}

var dataGetters = []string{"Get", "Access"}

var callEndings = []string{
	"WithNoTooltip", "NoTooltip", "WithNoIcon", "WithIcon", "NoIcon", "NoFormatting",
}

var textMarkupDatabases = map[loc.Markup]string{
	loc.MarkupKey:    LocalizationDatabase,
	loc.MarkupIcon:   TextIconDatabase,
	loc.MarkupFormat: TextFormattingDatabase,
}

// ResolveCallTypes returns the return data type after each step of dataCall, or "" where unlisted.
func (s *Schema) ResolveCallTypes(dataCall jomini.DataCall, dataContext string) []string {
	_, functions := s.ListCallOwners(dataCall, dataContext)
	types := make([]string, len(functions))
	for i, fn := range functions {
		types[i] = fn.Returns
	}

	return types
}

// ListCallOwners returns, for each step of dataCall, its owning data type and resolved
// DataFunction. An unknown step appends "" and an empty DataFunction and stops.
func (s *Schema) ListCallOwners(
	dataCall jomini.DataCall, dataContext string,
) ([]string, []DataFunction) {
	var owners []string
	var functions []DataFunction
	current := dataContext
	for i, step := range dataCall.Steps {
		fn, ok := s.DataTypes[current].Functions[step.Text]
		if !ok && i == 0 {
			current = GlobalType
			fn, ok = s.DataTypes[current].Functions[step.Text]
			if _, isType := s.DataTypes[step.Text]; !ok && isType {
				fn, ok, current = DataFunction{Returns: step.Text}, true, step.Text
			}
		}

		if !ok {
			return append(owners, ""), append(functions, DataFunction{})
		}

		owners = append(owners, current)
		functions = append(functions, fn)
		current = fn.Returns
	}

	return owners, functions
}

// FindFunction returns the DataFunction invoked at stepIndex of dataCall, or false if unknown.
func (s *Schema) FindFunction(
	dataCall jomini.DataCall, dataContext string, stepIndex int,
) (DataFunction, bool) {
	owners, _ := s.ListCallOwners(dataCall, dataContext)
	if stepIndex < 0 || stepIndex >= len(owners) || owners[stepIndex] == "" {
		return DataFunction{}, false
	}

	fn, ok := s.DataTypes[owners[stepIndex]].Functions[dataCall.Steps[stepIndex].Text]

	return fn, ok
}

// ReturnType returns fn's return type, or "" when the dump wrote [unregistered].
func ReturnType(fn DataFunction) string {
	if fn.Returns == dumpUnnamed {
		return ""
	}

	return fn.Returns
}

// FindUnlisted returns the index of the first unknown step in dataCall and the known data type
// reached immediately before it.
func (s *Schema) FindUnlisted(dataCall jomini.DataCall, dataContext string) (int, string, bool) {
	owners, functions := s.ListCallOwners(dataCall, dataContext)
	stepIndex := slices.Index(owners, "")
	if stepIndex < 0 {
		return 0, "", false
	}

	before := cmp.Or(dataContext, GlobalType)
	if stepIndex > 0 {
		before = ReturnType(functions[stepIndex-1])
	}

	return stepIndex, before, before != ""
}

// ResolveMacro expands leading data-binding macros in dataCall, returning an empty DataCall on a
// cycle.
func (s *Schema) ResolveMacro(dataCall jomini.DataCall, dataContext string) jomini.DataCall {
	expanded := make(map[string]bool)
	for len(dataCall.Steps) > 0 {
		first := dataCall.Steps[0]
		fn := s.DataTypes[GlobalType].Functions[first.Text]
		_, isOwn := s.DataTypes[dataContext].Functions[first.Text]
		expansion, ok := jomini.ParseCall(fn.Expansion, 0)
		if isOwn || !ok {
			return dataCall
		}

		if expanded[first.Text] {
			return jomini.DataCall{}
		}

		expanded[first.Text] = true
		arguments := make(map[string]jomini.Argument, len(fn.Arguments))
		for i, param := range fn.Arguments {
			if i < len(first.Arguments) {
				arguments[param] = first.Arguments[i]
			}
		}

		next := jomini.SubstituteCall(expansion, arguments)
		next.Steps = append(next.Steps, dataCall.Steps[1:]...)
		next.Span, next.Suffix = dataCall.Span, dataCall.Suffix
		dataCall = next
	}

	return dataCall
}

// ResolveDataContext returns the data type that a GUI widget's datacontext call establishes for
// enclosed widgets.
func (s *Schema) ResolveDataContext(dataCall jomini.DataCall, dataContext string) string {
	types := s.ResolveCallTypes(s.ResolveMacro(dataCall, dataContext), dataContext)
	if len(types) == 0 {
		return ""
	}

	return types[len(types)-1]
}

// ListCallReferences extracts definition references from single-quoted arguments in dataCall and
// any nested data calls.
func (s *Schema) ListCallReferences(dataCall jomini.DataCall, dataContext string) []Reference {
	var references []Reference
	dataCall = s.ResolveMacro(dataCall, dataContext)
	owners, functions := s.ListCallOwners(dataCall, dataContext)
	for i, step := range dataCall.Steps {
		argRules, hasRule := s.lookupFunctionArgs(step.Text)
		shownType, isShow := ParseShownType(step.Text)
		fallback := s.callFallbackDatabase(i, owners, functions, shownType, isShow)

		for pos, argument := range step.Arguments {
			if argument.DataCall != nil {
				references = append(references, s.ListCallReferences(*argument.DataCall, "")...)
			}

			if !argument.Quoted || argument.Span.IsEmpty() || argument.Text == "" {
				continue
			}

			database, inferred := fallback, false
			if hasRule {
				database = ""
				if pos < len(argRules) {
					database = argRules[pos].Database
					inferred = argRules[pos].OpenRef
				}
			}

			if hasRule && database == "" {
				continue
			}

			ref := Reference{
				Database: database,
				Name:     argument.Text,
				Span:     argument.Span,
				Inferred: inferred,
			}
			if hasRule && pos > 0 && step.Arguments[pos-1].Text != "" {
				ref.Name = s.JoinNested(database, step.Arguments[pos-1].Text, argument.Text)
			}

			references = append(references, ref)
		}
	}

	return references
}

func (s *Schema) lookupFunctionArgs(name string) ([]Field, bool) {
	if args, ok := s.FunctionRules[name]; ok {
		return args, true
	}

	args, ok := s.FunctionRules[TrimEndings(name)]

	return args, ok
}

func (s *Schema) callFallbackDatabase(
	idx int, owners []string, functions []DataFunction, shownType string, isShow bool,
) string {
	switch {
	case isShow:
		db, _ := s.ResolveTypeDatabase(shownType)

		return db

	case idx >= len(functions) || functions[idx].Returns == "":
		return ""

	case owners[idx] == topScopeType && functions[idx].Promote && s.isScopeDataType(functions[idx].Returns):
		return SavedScopesDatabase

	default:
		db, _ := s.ResolveTypeDatabase(functions[idx].Returns)

		return db
	}
}

func (s *Schema) isScopeDataType(dataType string) bool {
	for name, getter := range s.DataTypes[AnyScopeType].Functions {
		if getter.Returns == dataType &&
			s.IsScope(strings.ReplaceAll(ToPhrase(DropGetter(name)), " ", "_")) {
			return true
		}
	}

	return false
}

// HasFunctionRule reports whether facts declares explicit argument rules for functionName.
func (s *Schema) HasFunctionRule(functionName string) bool {
	_, ok := s.lookupFunctionArgs(functionName)

	return ok
}

// WalkEntries walks a parsed localization file and returns one Record per Entry with its key
// definition and markup references.
func (s *Schema) WalkEntries(file *loc.File) []Record {
	records := make([]Record, len(file.Entries))
	for pos, entry := range file.Entries {
		rec := &records[pos]
		rec.Category, rec.Defines = CategoryDefinition, true
		rec.Definition = &Copy{Database: LocalizationDatabase, Name: entry.Key, Span: entry.KeySpan}
		for _, seg := range entry.Segments {
			if seg.Markup == loc.MarkupCall {
				rec.References = append(rec.References, s.listTextCallReferences(seg)...)
			}

			for _, piece := range loc.ListNames(seg) {
				ref := Reference{
					Database: textMarkupDatabases[piece.Markup],
					Name:     piece.Text,
					Span:     piece.TextSpan,
				}
				rec.References = append(rec.References, ref)
			}
		}

		markInferredReferences(rec.References)
	}

	return records
}

func (s *Schema) listTextCallReferences(seg loc.Segment) []Reference {
	dataCall := seg.DataCall
	if dataCall == nil {
		return nil
	}

	references := s.ListCallReferences(*dataCall, "")
	if len(dataCall.Steps) == 1 && len(dataCall.Steps[0].Arguments) == 0 &&
		strings.EqualFold(dataCall.Suffix, conceptFormat) && s.Concepts != "" {
		step := dataCall.Steps[0]
		references = append(references, Reference{
			Database: s.Concepts,
			Name:     step.Text,
			Span:     step.Span,
		})
	}

	return references
}

// DescribeStep formats one data call step and its quoted arguments in plain words.
func (s *Schema) DescribeStep(step jomini.CallStep, dropsGetter bool) string {
	var quoted []string
	for _, arg := range step.Arguments {
		if arg.Quoted && arg.Text != "" {
			quoted = append(quoted, arg.Text)
		}
	}

	if s != nil && s.HasFunctionRule(step.Text) && len(quoted) > 0 {
		return ToPhrase(DropGetter(quoted[len(quoted)-1]))
	}

	name := step.Text
	if dropsGetter {
		name = DropGetter(name)
	}

	return strings.Join(append([]string{ToPhrase(name)}, quoted...), " ")
}

// TrimEndings strips presentation suffixes such as WithNoTooltip or NoIcon from a data function
// name.
func TrimEndings(function string) string {
	for _, ending := range callEndings {
		function = strings.TrimSuffix(function, ending)
	}

	return function
}

// ParseShownType extracts the data type from EU5 Show<Type>Name functions, returning false for any
// other function name.
func ParseShownType(function string) (string, bool) {
	dataType, isShow := strings.CutPrefix(TrimEndings(function), showPrefix)
	dataType, isName := strings.CutSuffix(dataType, showEnding)

	return dataType, isShow && isName && dataType != ""
}

// DropGetter strips a leading Get or Access prefix when followed by an uppercase letter.
func DropGetter(name string) string {
	for _, getter := range dataGetters {
		rest, ok := strings.CutPrefix(name, getter)
		if first, _ := utf8.DecodeRuneInString(rest); ok && unicode.IsUpper(first) {
			return rest
		}
	}

	return name
}
