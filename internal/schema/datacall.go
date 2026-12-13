package schema

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"paradox-modding-tools/internal/jomini"
)

// datacall.go follows the data calls written in localization and GUI text, as [ROOT.GetName],
// through the data types the dumps declare, and holds the facts of the data functions that no
// dump says.

// A DataType is one type of the data calls in localization and GUI text, as the data_types dumps
// list it.
type DataType struct {
	Key string

	// Functions are its data functions, by key.
	Functions map[string]DataFunction
}

// A DataFunction is one function of a data type, as GetName of Character.
type DataFunction struct {
	Key string

	// Returns is the data type it returns, as the dumps write it: [unregistered] where they do not
	// name it.
	Returns string

	Arguments   []string
	Description string

	// Expansion is the data call a data binding stands for, and "" for a function of the game's
	// own.
	Expansion string

	// Promote is whether the dumps declare it as a promote, which leads to an object and not to a
	// value.
	Promote bool
}

// ReturnType returns the data type the function returns, and "" with the cause where the dumps do
// not name it.
func (f DataFunction) ReturnType() (string, UnknownCause) {
	if f.Returns == "[unregistered]" {
		return "", CauseUnregistered
	}

	return f.Returns, ""
}

// GlobalDataType is the data type a data call's first step is looked up on where the type its
// block starts from does not have it.
const GlobalDataType = "Global"

// ScopeDataType is the data type of a scope of any type. Its functions lead to the data type of
// each scope type.
const ScopeDataType = "Scope"

// A DataCallStep is one step of a data call, followed through the data types the dumps declare.
type DataCallStep struct {
	jomini.DataCallStep

	// Function is the data function the step calls, and nil for a first step that names a data
	// type, as Character in Character.GetName, and for a step no dump declares.
	Function *DataFunction

	// DataType is the data type the call has reached after the step, and "" where it is not known.
	DataType string

	// Cause is why PMT does not follow the step, or does not know what it returns, and "" where it
	// does.
	Cause UnknownCause
}

// ResolveDataCall follows a data call step by step from the data type its block starts from, ""
// for none. The first step is looked up on that type, then on Global, and may name a data type
// itself. Each later step is looked up on the type the step before returns. A step no dump
// declares for the type reached is not followed, and neither is any step after it.
func (s *Schema) ResolveDataCall(dataCall jomini.DataCall, baseType string) []DataCallStep {
	steps := make([]DataCallStep, len(dataCall.Steps))
	dataType, stop := baseType, UnknownCause("")
	for position, step := range dataCall.Steps {
		steps[position].DataCallStep = step
		if stop != "" {
			steps[position].Cause = stop
			continue
		}

		function, ok := s.DataTypes[dataType].Functions[step.Text]
		if !ok && position == 0 {
			function, ok = s.DataTypes[GlobalDataType].Functions[step.Text]
			if _, isType := s.DataTypes[step.Text]; !ok && isType {
				steps[position].DataType, dataType = step.Text, step.Text
				continue
			}
		}

		if !ok {
			stop = CauseDataCallStep
			continue
		}

		steps[position].Function = &function
		dataType, steps[position].Cause = function.ReturnType()
		steps[position].DataType = dataType
		if steps[position].Cause == CauseUnregistered {
			stop = CauseUnregisteredBefore
		}
	}

	return steps
}

// FindUnlisted returns the first step of a data call that no dump declares, and the data type the
// call had reached before it. It returns false where every step is declared, and where that type
// is not known.
func (s *Schema) FindUnlisted(dataCall jomini.DataCall, baseType string) (int, string, bool) {
	before := baseType
	if before == "" {
		before = GlobalDataType
	}

	for position, step := range s.ResolveDataCall(dataCall, baseType) {
		if step.Function == nil && step.DataType == "" && step.Cause == "" {
			return position, before, before != ""
		}

		before = step.DataType
	}

	return 0, "", false
}

// ResolveBaseType returns the data type that a GUI block's datacontext sets for the data calls
// inside it, and "" where the dumps do not say what the data call returns.
func (s *Schema) ResolveBaseType(dataCall jomini.DataCall, baseType string) string {
	expanded, _ := s.ResolveMacro(dataCall, baseType)
	steps := s.ResolveDataCall(expanded, baseType)
	if len(steps) == 0 {
		return ""
	}

	return steps[len(steps)-1].DataType
}

// ResolveMacro replaces the data binding macros a data call starts with by the data calls they
// stand for, with their arguments filled in. A first step that is a function of the data type the
// block starts from is no macro. A macro that leads back to itself gives an empty data call and
// the cause.
func (s *Schema) ResolveMacro(dataCall jomini.DataCall, baseType string) (jomini.DataCall, UnknownCause) {
	expanded := map[string]bool{}
	for len(dataCall.Steps) > 0 {
		first := dataCall.Steps[0]
		function := s.DataTypes[GlobalDataType].Functions[first.Text]
		_, isOwn := s.DataTypes[baseType].Functions[first.Text]
		expansion, ok := jomini.ParseDataCall(function.Expansion, 0)
		if isOwn || !ok {
			return dataCall, ""
		}

		if expanded[first.Text] {
			return jomini.DataCall{}, CauseMacroRepeated
		}

		expanded[first.Text] = true
		arguments := map[string]jomini.DataCallArgument{}
		for position, parameter := range function.Arguments {
			if position < len(first.Arguments) {
				arguments[parameter] = first.Arguments[position]
			}
		}

		next := jomini.ReplaceArguments(expansion, arguments)
		next.Steps = append(next.Steps, dataCall.Steps[1:]...)
		next.Span, next.Suffix = dataCall.Span, dataCall.Suffix
		dataCall = next
	}

	return dataCall, ""
}

// stepDatabases are the databases whose definitions a data call writes by key as one of its steps,
// though no dump lists them as data functions: a data binding is called by its own key, as a
// customizable localization is.
var stepDatabases = []string{"data_binding", CustomLocalization}

// ListStepDatabases returns the databases whose definitions a data call writes by key as a step.
func ListStepDatabases() []string {
	return slices.Clone(stepDatabases)
}

// GUIDefineCall is the data function that reads a define. Its row of the argument databases gives
// the databases of the defines.
const GUIDefineCall = "GetDefine"

// A DataFunctionKey is a data function's key without an ending such as NoTooltip.
type DataFunctionKey string

// argumentDatabases holds the data functions whose quoted arguments are keys, each with the
// database of each argument in order, "" for one that is no key. A row cites where its function
// was read where the dumps do not say.
var argumentDatabases = map[DataFunctionKey][]string{
	// the dumps' expansion is AddLocalizationIf(Condition, LocKey)
	"AddLocalizationIf": {"", Localization},
	"Concept":           {"game_concepts"},
	// EU5 customizable_localization.info:25
	"Custom": {CustomLocalization},
	// CK3's Character.Custom2(Arg0, Arg1) names one by its first argument
	"Custom2": {CustomLocalization},
	// Vic3's [GetArticleType('support_independence').GetName]; the dumps give its type no database
	"GetArticleType": {"treaty_articles"},
	"GetCustom":      {CustomLocalization},
	GUIDefineCall:    {"defines", DefineDatabase},
	// CK3's religion families; the dumps give its type no database
	"GetReligionFamily": {"religion/religion_family_types"},
	// CK3's [GetTerrain( 'hills' ).GetName]; the dumps give its type no database
	"GetTerrain": {"terrain_types"},
	// the dumps' AddLocalizationIf expansion calls it
	"Localize": {Localization},
	// CK3 gui/shared/mapmodes.gui:26, [SetMapMode('baronies')]
	"SetMapMode": {"gfx/map/map_modes"},
	// EU5's Show<type>Name functions whose type the dumps give no database, as
	// [ShowTownRightsName('ville_franche_town_rights')]
	"ShowHegemonyName":           {"hegemons"},
	"ShowLocationName":           {namedLocations},
	"ShowModifierTypeName":       {"modifier_type_definitions"},
	"ShowMovementDefinitionName": {"movements"},
	"ShowPaymentName":            {"international_organization_payments"},
	"ShowProvinceDefinitionName": {"map_data/definitions.province"},
	"ShowRelationTypeName":       {"scripted_relations"},
	"ShowSpecialStatusName":      {"international_organization_special_statuses"},
	"ShowTownRightsName":         {"town_rights"},
	"ShowUnitDefinitionName":     {"unit_types"},
	"ShowWorkOfArtTypeName":      {"artist_work"},
}

// LookupArgumentDatabases returns the database of each quoted argument of a data function, "" for
// one that is no key, and false for a function whose arguments name nothing. An ending such as
// NoTooltip is trimmed first.
func LookupArgumentDatabases(function string) ([]string, bool) {
	databases, ok := argumentDatabases[DataFunctionKey(TrimEndings(function))]

	return databases, ok
}

// functionEndings are the endings of a data function's key that only turn its tooltip, icon or
// formatting on or off. They are trimmed in this order, so CK3's GetNameWithIconNoTooltip is
// GetName.
var functionEndings = []string{"WithNoTooltip", "NoTooltip", "WithNoIcon", "WithIcon", "NoIcon", "NoFormatting"}

// TrimEndings returns a data function's key without the endings that only turn its tooltip, icon
// or formatting on or off, as GetName for GetNameWithNoTooltip.
func TrimEndings(function string) string {
	for _, ending := range functionEndings {
		function = strings.TrimSuffix(function, ending)
	}

	return function
}

// ParseShownType returns the data type an EU5 Show<type>Name function names, as Goods for
// ShowGoodsNameWithNoTooltip, and false for any other function. Such a function shows the name of
// the definition its argument names: ShowGoodsName('wood') shows Wood.
func ParseShownType(function string) (string, bool) {
	dataType, isShown := strings.CutPrefix(TrimEndings(function), "Show")
	dataType, isName := strings.CutSuffix(dataType, "Name")

	return dataType, isShown && isName && dataType != ""
}

// getters are the words a data function's key starts with where it only leads to an object, as
// Get in GetPlayer.
var getters = []string{"Get", "Access"}

// TrimGetter returns a data function's key without the Get or Access it starts with, as FirstName
// for GetFirstName. A key with no capital letter after that word, as Getaway, stays as it is.
func TrimGetter(function string) string {
	for _, getter := range getters {
		rest, ok := strings.CutPrefix(function, getter)
		if first, _ := utf8.DecodeRuneInString(rest); ok && unicode.IsUpper(first) {
			return rest
		}
	}

	return function
}

// gendered are the parts of the keys of the data functions that show one word for a woman and
// another for a man: GetHerHis shows "her" or "his", GetWomanMan "woman" or "man". They are the
// parts the three games' English texts call, counted on their installs. EU5 also writes them the
// other way round, as GetHisHer.
var gendered = []string{
	"she", "he", "her", "his", "him", "hers", "herself", "himself", "woman", "man", "women", "men", "lady", "lord",
	"mother", "father", "wife", "husband", "daughter", "son", "sister", "brother",
}

// IsGendered reports whether a part of a data function's key, in lower case, shows one word for a
// woman and another for a man.
func IsGendered(functionPart string) bool {
	return slices.Contains(gendered, functionPart)
}

// FindDataCallStep returns the step of a data call written at a byte offset, followed as
// ResolveDataCall follows it, with its data function's description and what it returns. A data
// call given as an argument is followed from Global. It returns false where no step is written at
// the offset.
func (s *Schema) FindDataCallStep(dataCall jomini.DataCall, baseType string, offset int) (DataCallStep, bool) {
	for _, step := range s.ResolveDataCall(dataCall, baseType) {
		if step.Span.Contains(offset) {
			return step, true
		}

		for _, argument := range step.Arguments {
			if argument.DataCall != nil && argument.DataCall.Span.Contains(offset) {
				return s.FindDataCallStep(*argument.DataCall, "", offset)
			}
		}
	}

	return DataCallStep{}, false
}

// FindReturnDatabase returns the database of a data call step's quoted arguments where no row
// gives one, given the data type the step's function belongs to, and the cause where the data
// type's words fit several databases.
func (s *Schema) FindReturnDatabase(owner string, step DataCallStep) (string, UnknownCause) {
	// the data type of the global SCOPE, whose functions that lead to a scope read a saved scope by
	// its key, as SCOPE.sC('heir') does (data_types_script.txt:797-800 in CK3, :54-57 in Vic3 and
	// EU5)
	const topScopeType = "TopScope"

	shown, isShown := ParseShownType(step.Text)
	returned := step.DataType
	if step.Function != nil {
		returned = step.Function.Returns
	}

	switch {
	case isShown:
		return s.ResolveTypeDatabase(shown)
	case returned == "":
		return "", ""
	case owner == topScopeType && step.Function != nil && step.Function.Promote && s.isScopeType(returned):
		return SavedScopes, ""
	}

	return s.ResolveTypeDatabase(returned)
}

// isScopeType reports whether a data type is that of one of the scope types.
func (s *Schema) isScopeType(dataType string) bool {
	for key, function := range s.DataTypes[ScopeDataType].Functions {
		if function.Returns == dataType && s.IsScope(strings.ReplaceAll(ToPhrase(TrimGetter(key)), " ", "_")) {
			return true
		}
	}

	return false
}
