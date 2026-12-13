package walk

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

func TestDescribeDataCallStep(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: "GetRelation('lover')", want: "relation lover"},
		{text: "Custom('GetDaughterSon')", want: "daughter son"},
		{text: "GetNameNoTooltip", want: "name"},
		{text: "IsTabSelected('')", want: "is tab selected"},
		{text: "AccessPlayer", want: "player"},
	}

	for _, test := range tests {
		if got := DescribeDataCallStep(parseDataCall(t, test.text).Steps[0]); got != test.want {
			t.Errorf("DescribeDataCallStep(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestSampleDataCall(t *testing.T) {
	gameSchema := makeTextSchema()
	workspace := testWorkspace{}
	tests := []struct {
		text string
		want DataCallOutput
	}{
		{text: "GetPlayer.GetGold|=0", want: OutputNumber},
		{text: "GetPlayer.GetBirthDate", want: OutputDate},
		{text: "GetPlayer.GetName", want: OutputText},
		{text: "GetPlayer.Unknown", want: OutputText},
	}

	for _, test := range tests {
		dataCall := parseDataCall(t, test.text)
		sample, got := SampleDataCall(gameSchema, workspace, dataCall, "")
		again, _ := SampleDataCall(gameSchema, workspace, dataCall, "")
		if got != test.want || sample != again || (sample == "") != (got == OutputText) {
			t.Errorf("SampleDataCall(%q) = %q, %q, then %q, want the same sample each time, of %q", test.text, sample,
				got, again, test.want)
		}
	}
}

func TestToCondition(t *testing.T) {
	gameSchema := makeDataCallSchema()
	tests := []struct {
		text string
		want []described
	}{
		{text: "IsTabSelected('x')", want: []described{{Text: "is tab selected", Value: "x"}}},
		{text: "GetPlayer.IsAlive", want: []described{{Subject: "player", Text: "is alive"}}},
		{
			text: "And(GetPlayer.IsAlive, Not(IsTabSelected('a')))",
			want: []described{
				{Text: "all of"},
				{Depth: 1, Subject: "player", Text: "is alive"},
				{Depth: 1, Prefix: "not", Text: "is tab selected", Value: "a", Refused: true},
			},
		},
		{
			text: "GetVariableSystem.NotExistOrHasValue('tab', 'x')",
			want: []described{
				{Text: "any of"},
				{Depth: 1, Prefix: "not", Subject: "variable system", Text: "exists tab", Refused: true},
				{Depth: 1, Subject: "variable system", Text: "has value tab", Value: "x"},
			},
		},
	}

	for _, test := range tests {
		got := listDescribed([]Condition{ToCondition(gameSchema, parseDataCall(t, test.text), "")}, 0)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ToCondition(%q) (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestToCondition_DataCall(t *testing.T) {
	condition := ToCondition(makeDataCallSchema(), parseDataCall(t, "GetPlayer.IsTabSelected('x')"), "")
	asked := condition.DataCall.Steps[1].Arguments[0]
	if asked.Text != "" || !asked.Quoted {
		t.Errorf("ToCondition(GetPlayer.IsTabSelected('x')).DataCall's argument = %+v, want it quoted and empty", asked)
	}
}

func TestExpandText(t *testing.T) {
	workspace := testWorkspace{localizations: map[string]string{"name": "You"}}
	tests := []struct {
		text string
		want []string
	}{
		{text: "Hi $name$!", want: []string{"plain Hi ", "plain You", "plain !"}},
		{text: "#tooltip:[GetX],tt Bold#! x", want: []string{"format tooltip:[GetX],tt", "plain Bold", "format ", "plain  x"}},
		{text: "a[Nbsp]b", want: []string{"plain a", "plain  ", "plain b"}},
		{text: "$missing$", want: []string{"key missing"}},
	}

	for _, test := range tests {
		var got []string
		for _, segment := range ExpandText(workspace, test.text) {
			got = append(got, segmentClassTexts[segment.SegmentClass]+" "+segment.Text)
		}

		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ExpandText(%q) (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestDescribeText(t *testing.T) {
	gameSchema := makeTextSchema()
	workspace := makeTextWorkspace()
	tests := []struct {
		text   string
		values map[string]string
		want   string
	}{
		{text: "Hello $name$", want: "Hello World"},
		{text: `#bold Strong#! text\nnext`, want: "Strong text next"},
		{text: "[Glossary('Genghis Khan', 'GENGHIS_KHAN_GLOSS')]", want: "Genghis Khan"},
		{text: "[faith|E] or [Custom('MyCustom')]", want: "Faith or daughter or son"},
		{text: "[GetTextIcon('gold')]Gold", want: "Gold"},
		{text: "a[Nbsp]b", want: "a b"},
		{text: "Hail $RULER_TITLE$", want: "Hail [ruler title]"},
		{text: "$loop$", want: "[loop]"},
		{text: "[GetPlayer.GetName]", want: "[name]"},
		{text: "$AMOUNT$ gold", values: map[string]string{"AMOUNT": "5"}, want: "5 gold"},
	}

	for _, test := range tests {
		if got := DescribeText(gameSchema, workspace, test.text, test.values); got != test.want {
			t.Errorf("DescribeText(%q, %v) = %q, want %q", test.text, test.values, got, test.want)
		}
	}
}

func TestDescribeDataCall(t *testing.T) {
	gameSchema := makeTextSchema()
	workspace := makeTextWorkspace()
	tests := []struct {
		text string
		want string
	}{
		{text: "actor.GetFaith.GetAdjective", want: "actor's faith adjective"},
		{text: "GetHerHis", want: "her/his"},
		{text: "Custom('RelationToMe')", want: "relation to me"},
		{text: "Custom('MyCustom')", want: "daughter or son"},
		{text: "faith|E", want: "Faith"},
		{text: "GetTextIcon('gold')"},
	}

	for _, test := range tests {
		if got := DescribeDataCall(gameSchema, workspace, parseDataCall(t, test.text)); got != test.want {
			t.Errorf("DescribeDataCall(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func makeDataCallSchema() *schema.Schema {
	return &schema.Schema{DataTypes: map[string]schema.DataType{
		schema.GlobalDataType: {Key: schema.GlobalDataType, Functions: map[string]schema.DataFunction{
			"GetPlayer": {Key: "GetPlayer", Returns: "Character"},
			"IsZero": {
				Key: "IsZero", Returns: "bool", Arguments: []string{"Value"},
				Expansion: "EqualTo_int32(Value, '(int32)0')",
			},
			"Player":            {Key: "Player", Returns: "Character", Expansion: "GetPlayer"},
			"Loop":              {Key: "Loop", Expansion: "Loop"},
			"GetVariableSystem": {Key: "GetVariableSystem", Returns: variableSystem},
			"IsTabSelected":     {Key: "IsTabSelected", Returns: "bool"},
		}},
		"Character": {Key: "Character", Functions: map[string]schema.DataFunction{
			"GetName":      {Key: "GetName", Returns: "CString"},
			"GetHidden":    {Key: "GetHidden", Returns: "[unregistered]"},
			"IsZero":       {Key: "IsZero", Returns: "bool"},
			"IsAlive":      {Key: "IsAlive", Returns: "bool"},
			"GetGold":      {Key: "GetGold", Returns: "int32"},
			"GetBirthDate": {Key: "GetBirthDate", Returns: "CString"},
		}},
		"Country": {Key: "Country", Functions: map[string]schema.DataFunction{
			"GetRuler": {Key: "GetRuler", Returns: "Character"},
		}},
		variableSystem: {Key: variableSystem, Functions: map[string]schema.DataFunction{
			variableExists:   {Key: variableExists, Returns: "bool"},
			variableHasValue: {Key: variableHasValue, Returns: "bool"},
		}},
		"CString": {Key: "CString"},
	}}
}

// makeTextSchema returns the data calls' schema as CK3's, with its game concepts.
func makeTextSchema() *schema.Schema {
	gameSchema := makeDataCallSchema()
	gameSchema.Game, gameSchema.Concepts = game.CK3, "game_concepts"

	return gameSchema
}

// makeTextWorkspace returns a workspace of a few texts, a game concept and a customizable
// localization.
func makeTextWorkspace() testWorkspace {
	return testWorkspace{
		localizations: map[string]string{
			"name": "World", "game_concept_faith": "Faith", "daughter": "daughter", "son": "son", "loop": "$loop$",
		},
		winners: map[string]string{
			"game_concepts:faith": "faith = { }",
			"customizable_localization:MyCustom": "MyCustom = { text = { localization_key = daughter } " +
				"text = { localization_key = son } }",
		},
	}
}

// segmentClassTexts are the segment classes as a test writes them.
var segmentClassTexts = map[loc.SegmentClass]string{
	loc.SegmentPlain: "plain", loc.SegmentKey: "key", loc.SegmentDataCall: "data-call", loc.SegmentFormat: "format",
	loc.SegmentIcon: "icon", loc.SegmentLineBreak: "line-break",
}

func parseDataCall(t *testing.T, text string) jomini.DataCall {
	t.Helper()

	dataCall, ok := jomini.ParseDataCall(text, 0)
	if !ok {
		t.Fatalf("parse the data call %q", text)
	}

	return dataCall
}
