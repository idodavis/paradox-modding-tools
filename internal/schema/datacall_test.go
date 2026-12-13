package schema

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/jomini"
)

func TestDataFunction_ReturnType(t *testing.T) {
	tests := []struct {
		function  DataFunction
		want      string
		wantCause UnknownCause
	}{
		{function: DataFunction{Key: "GetName", Returns: "CString"}, want: "CString"},
		{function: DataFunction{Key: "GetHidden", Returns: "[unregistered]"}, wantCause: CauseUnregistered},
	}

	for _, test := range tests {
		got, cause := test.function.ReturnType()
		if got != test.want || cause != test.wantCause {
			t.Errorf("%+v.ReturnType() = %q, %q, want %q, %q", test.function, got, cause, test.want, test.wantCause)
		}
	}
}

func TestSchema_ResolveDataCall(t *testing.T) {
	schema := makeDataCallSchema()
	global, character := schema.DataTypes[GlobalDataType].Functions, schema.DataTypes["Character"].Functions
	getPlayer, getName, getHidden := global["GetPlayer"], character["GetName"], character["GetHidden"]
	getRuler := schema.DataTypes["Country"].Functions["GetRuler"]

	tests := []struct {
		text     string
		baseType string
		want     []DataCallStep
	}{
		{
			text: "GetPlayer.GetName",
			want: []DataCallStep{
				{DataCallStep: makeDataCallStep("GetPlayer", 0), Function: &getPlayer, DataType: "Character"},
				{DataCallStep: makeDataCallStep("GetName", 10), Function: &getName, DataType: "CString"},
			},
		},
		{
			text: "Character.GetName",
			want: []DataCallStep{
				{DataCallStep: makeDataCallStep("Character", 0), DataType: "Character"},
				{DataCallStep: makeDataCallStep("GetName", 10), Function: &getName, DataType: "CString"},
			},
		},
		{
			text: "GetRuler", baseType: "Country",
			want: []DataCallStep{
				{DataCallStep: makeDataCallStep("GetRuler", 0), Function: &getRuler, DataType: "Character"},
			},
		},
		{
			text: "GetPlayer.Unknown.GetName",
			want: []DataCallStep{
				{DataCallStep: makeDataCallStep("GetPlayer", 0), Function: &getPlayer, DataType: "Character"},
				{DataCallStep: makeDataCallStep("Unknown", 10)},
				{DataCallStep: makeDataCallStep("GetName", 18), Cause: CauseDataCallStep},
			},
		},
		{
			text: "GetPlayer.GetHidden.GetName",
			want: []DataCallStep{
				{DataCallStep: makeDataCallStep("GetPlayer", 0), Function: &getPlayer, DataType: "Character"},
				{DataCallStep: makeDataCallStep("GetHidden", 10), Function: &getHidden, Cause: CauseUnregistered},
				{DataCallStep: makeDataCallStep("GetName", 20), Cause: CauseUnregisteredBefore},
			},
		},
	}

	for _, test := range tests {
		got := schema.ResolveDataCall(parseDataCall(t, test.text), test.baseType)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ResolveDataCall(%q, %q) differs (-want +got):\n%s", test.text, test.baseType, diff)
		}
	}
}

func TestSchema_FindUnlisted(t *testing.T) {
	schema := makeDataCallSchema()

	tests := []struct {
		text         string
		baseType     string
		want         int
		wantDataType string
		wantOK       bool
	}{
		{text: "GetPlayer.GetName"},
		{text: "GetPlayer.Unknown.GetName", want: 1, wantDataType: "Character", wantOK: true},
		{text: "Unknown", wantDataType: GlobalDataType, wantOK: true},
		{text: "Unknown", baseType: "Country", wantDataType: "Country", wantOK: true},
		{text: "GetPlayer.GetHidden.Unknown"},
	}

	for _, test := range tests {
		got, dataType, ok := schema.FindUnlisted(parseDataCall(t, test.text), test.baseType)
		if got != test.want || dataType != test.wantDataType || ok != test.wantOK {
			t.Errorf("FindUnlisted(%q, %q) = %d, %q, %v, want %d, %q, %v", test.text, test.baseType, got, dataType, ok,
				test.want, test.wantDataType, test.wantOK)
		}
	}
}

func TestSchema_ResolveBaseType(t *testing.T) {
	schema := makeDataCallSchema()

	tests := []struct {
		text     string
		baseType string
		want     string
	}{
		{text: "GetPlayer", want: "Character"},
		{text: "GetRuler.GetName", baseType: "Country", want: "CString"},
		{text: "Player", want: "Character"},
		{text: "GetPlayer.GetHidden"},
		{text: "Loop"},
	}

	for _, test := range tests {
		if got := schema.ResolveBaseType(parseDataCall(t, test.text), test.baseType); got != test.want {
			t.Errorf("ResolveBaseType(%q, %q) = %q, want %q", test.text, test.baseType, got, test.want)
		}
	}
}

func TestSchema_ResolveMacro(t *testing.T) {
	schema := makeDataCallSchema()

	expanded, _ := schema.ResolveMacro(parseDataCall(t, "IsZero(GetPlayer.GetGold)"), "")
	if len(expanded.Steps) != 1 || expanded.Steps[0].Text != "EqualTo_int32" {
		t.Fatalf("ResolveMacro(IsZero(GetPlayer.GetGold)) steps = %+v, want EqualTo_int32 alone", expanded.Steps)
	}

	argument := expanded.Steps[0].Arguments[0]
	if argument.DataCall == nil || argument.DataCall.Steps[0].Text != "GetPlayer" || argument.Span.IsEmpty() {
		t.Errorf("ResolveMacro(IsZero(GetPlayer.GetGold)) first argument = %+v, want GetPlayer.GetGold where "+
			"it is written", argument)
	}

	tests := []struct {
		text      string
		baseType  string
		want      []string
		wantCause UnknownCause
	}{
		{text: "Player.GetName", want: []string{"GetPlayer", "GetName"}},
		{text: "GetPlayer.GetName", want: []string{"GetPlayer", "GetName"}},
		{text: "IsZero", baseType: "Character", want: []string{"IsZero"}},
		{text: "Loop.GetName", wantCause: CauseMacroRepeated},
	}

	for _, test := range tests {
		dataCall, cause := schema.ResolveMacro(parseDataCall(t, test.text), test.baseType)
		var got []string
		for _, step := range dataCall.Steps {
			got = append(got, step.Text)
		}

		if !slices.Equal(got, test.want) || cause != test.wantCause {
			t.Errorf("ResolveMacro(%q, %q) = steps %q, %q, want steps %q, %q", test.text, test.baseType, got, cause,
				test.want, test.wantCause)
		}
	}
}

func TestLookupArgumentDatabases(t *testing.T) {
	tests := []struct {
		function string
		want     []string
		wantOK   bool
	}{
		{function: "GetDefine", want: []string{"defines", DefineDatabase}, wantOK: true},
		{function: "ShowTownRightsNameNoTooltip", want: []string{"town_rights"}, wantOK: true},
		{function: "GetName"},
	}

	for _, test := range tests {
		got, ok := LookupArgumentDatabases(test.function)
		if !slices.Equal(got, test.want) || ok != test.wantOK {
			t.Errorf("LookupArgumentDatabases(%q) = %q, %v, want %q, %v", test.function, got, ok, test.want, test.wantOK)
		}
	}
}

func TestTrimEndings(t *testing.T) {
	tests := []struct {
		function string
		want     string
	}{
		{function: "GetNameWithNoTooltip", want: "GetName"},
		{function: "GetNameWithIconNoTooltip", want: "GetName"},
		{function: "GetNameNoFormatting", want: "GetName"},
		{function: "GetName", want: "GetName"},
	}

	for _, test := range tests {
		if got := TrimEndings(test.function); got != test.want {
			t.Errorf("TrimEndings(%q) = %q, want %q", test.function, got, test.want)
		}
	}
}

func TestParseShownType(t *testing.T) {
	tests := []struct {
		function string
		want     string
		wantOK   bool
	}{
		{function: "ShowGoodsNameWithNoTooltip", want: "Goods", wantOK: true},
		{function: "ShowName"},
		{function: "GetName", want: "GetName"},
	}

	for _, test := range tests {
		got, ok := ParseShownType(test.function)
		if ok != test.wantOK || ok && got != test.want {
			t.Errorf("ParseShownType(%q) = %q, %v, want %q, %v", test.function, got, ok, test.want, test.wantOK)
		}
	}
}

func TestTrimGetter(t *testing.T) {
	tests := []struct {
		function string
		want     string
	}{
		{function: "GetFirstName", want: "FirstName"},
		{function: "AccessPlayer", want: "Player"},
		{function: "Getaway", want: "Getaway"},
		{function: "Get", want: "Get"},
	}

	for _, test := range tests {
		if got := TrimGetter(test.function); got != test.want {
			t.Errorf("TrimGetter(%q) = %q, want %q", test.function, got, test.want)
		}
	}
}

func TestIsGendered(t *testing.T) {
	tests := []struct {
		functionPart string
		want         bool
	}{
		{functionPart: "her", want: true},
		{functionPart: "daughter", want: true},
		{functionPart: "name", want: false},
	}

	for _, test := range tests {
		if got := IsGendered(test.functionPart); got != test.want {
			t.Errorf("IsGendered(%q) = %v, want %v", test.functionPart, got, test.want)
		}
	}
}

func TestSchema_FindDataCallStep(t *testing.T) {
	schema := makeDataCallSchema()
	tests := []struct {
		text   string
		offset int
		want   string
		wantOK bool
	}{
		{text: "GetPlayer.GetName", offset: 0, want: "GetPlayer", wantOK: true},
		{text: "GetPlayer.GetName", offset: 12, want: "GetName", wantOK: true},
		{text: "IsZero(GetPlayer.GetGold)", offset: 18, want: "GetGold", wantOK: true},
		{text: "GetPlayer.GetName", offset: 40},
	}

	for _, test := range tests {
		step, ok := schema.FindDataCallStep(parseDataCall(t, test.text), "", test.offset)
		got := ""
		if step.Function != nil {
			got = step.Function.Key
		}

		if got != test.want || ok != test.wantOK {
			t.Errorf("FindDataCallStep(%q, %d) = function %q, %v, want %q, %v", test.text, test.offset, got, ok,
				test.want, test.wantOK)
		}
	}
}

func makeDataCallSchema() *Schema {
	return &Schema{DataTypes: map[string]DataType{
		GlobalDataType: {Key: GlobalDataType, Functions: map[string]DataFunction{
			"GetPlayer": {Key: "GetPlayer", Returns: "Character"},
			"IsZero": {
				Key: "IsZero", Returns: "bool", Arguments: []string{"Value"},
				Expansion: "EqualTo_int32(Value, '(int32)0')",
			},
			"Player": {Key: "Player", Returns: "Character", Expansion: "GetPlayer"},
			"Loop":   {Key: "Loop", Expansion: "Loop"},
		}},
		"Character": {Key: "Character", Functions: map[string]DataFunction{
			"GetName":   {Key: "GetName", Returns: "CString"},
			"GetHidden": {Key: "GetHidden", Returns: "[unregistered]"},
			"IsZero":    {Key: "IsZero", Returns: "bool"},
			"GetGold":   {Key: "GetGold", Returns: "int32"},
		}},
		"Country": {Key: "Country", Functions: map[string]DataFunction{
			"GetRuler": {Key: "GetRuler", Returns: "Character"},
		}},
		"CString": {Key: "CString"},
	}}
}

// makeDataCallStep returns a step of no arguments written at the given start.
func makeDataCallStep(text string, start int) jomini.DataCallStep {
	return jomini.DataCallStep{Text: text, Span: jomini.Span{Start: start, End: start + len(text)}}
}

func parseDataCall(t *testing.T, text string) jomini.DataCall {
	t.Helper()

	dataCall, ok := jomini.ParseDataCall(text, 0)
	if !ok {
		t.Fatalf("parse the data call %q", text)
	}

	return dataCall
}
