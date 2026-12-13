package walk

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

func TestFillConditions(t *testing.T) {
	brave := Reference{Database: "traits", Key: "brave"}
	conditions := []Condition{
		{Text: "has trait", Negated: true},
		{References: []Reference{brave}},
		{Text: "none of", KeywordClass: schema.KeywordClassLogical, Negated: true, Conditions: []Condition{
			{Text: "is adult"},
			{References: []Reference{brave}},
			{References: []Reference{brave, brave}},
			{Text: "is ruler", Negated: true},
		}},
	}
	FillConditions(conditions)

	want := []described{
		{Prefix: "not", Text: "has trait", Refused: true},
		{Prefix: "with", References: []string{"traits:brave"}},
		{Text: "none of", Refused: true},
		{Depth: 1, Text: "is adult", Refused: true},
		{Depth: 1, Prefix: "without", Refused: true, References: []string{"traits:brave"}},
		{Depth: 1, Prefix: "with none of", Refused: true, References: []string{"traits:brave", "traits:brave"}},
		{Depth: 1, Prefix: "not", Text: "is ruler"},
	}
	if diff := cmp.Diff(want, listDescribed(conditions, 0)); diff != "" {
		t.Errorf("FillConditions() (-want +got):\n%s", diff)
	}
}

func TestDescribeGate(t *testing.T) {
	brave := Reference{Database: "traits", Key: "brave"}
	tests := []struct {
		conditions []Condition
		want       string
	}{
		{want: "only if"},
		{conditions: []Condition{{Text: "is adult"}}, want: "only if"},
		{conditions: []Condition{{Text: "is adult", Negated: true}}, want: "only if not"},
		{conditions: []Condition{{References: []Reference{brave}}}, want: "only with"},
		{conditions: []Condition{{References: []Reference{brave}, Negated: true}}, want: "only without"},
	}

	for _, test := range tests {
		FillConditions(test.conditions)
		if got := DescribeGate(test.conditions); got != test.want {
			t.Errorf("DescribeGate(%+v) = %q, want %q", test.conditions, got, test.want)
		}
	}
}

func TestDescribeConditions(t *testing.T) {
	gameSchema := makeConditionSchema()
	workspace := testWorkspace{localizations: map[string]string{"tip_key": "Is #bold brave#!"}}
	tests := []struct {
		name    string
		trigger string
		want    []described
	}{
		{
			name:    "trigger_and_its_value",
			trigger: "has_trait = brave",
			want:    []described{{Text: "has trait", Value: "brave", References: []string{"traits:brave"}}},
		},
		{
			name:    "negated_block_of_one_folds",
			trigger: "NOT = { has_trait = craven }",
			want: []described{
				{Prefix: "not", Text: "has trait", Value: "craven", Refused: true, References: []string{"traits:craven"}},
			},
		},
		{
			name:    "negated_block_of_several",
			trigger: "NOR = { has_trait = craven has_trait = shy }",
			want: []described{
				{Text: "none of", Refused: true},
				{Depth: 1, Text: "has trait", Value: "craven", Refused: true, References: []string{"traits:craven"}},
				{Depth: 1, Text: "has trait", Value: "shy", Refused: true, References: []string{"traits:shy"}},
			},
		},
		{
			name:    "event_target_becomes_the_subject",
			trigger: "father = { has_trait = brave }",
			want:    []described{{Subject: "father", Text: "has trait", Value: "brave", References: []string{"traits:brave"}}},
		},
		{
			name:    "list_said_by_its_phrase",
			trigger: "any_courtier = { has_trait = brave }",
			want: []described{
				{Text: "any courtier where"},
				{Depth: 1, Text: "has trait", Value: "brave", References: []string{"traits:brave"}},
			},
		},
		{
			name:    "comparison_and_no",
			trigger: "gold >= 10 is_adult = no",
			want:    []described{{Text: "gold at least", Value: "10"}, {Prefix: "not", Text: "is adult", Refused: true}},
		},
		{
			name:    "exists_and_a_saved_scope",
			trigger: "exists = scope:friend father = scope:friend",
			want: []described{
				{Subject: "scope:friend", Text: "exists"},
				{Subject: "father", Text: "is", Value: "scope:friend", Scope: true},
			},
		},
		{
			name:    "tooltip_said_by_its_text",
			trigger: "custom_tooltip = tip_key custom_description = missing_key",
			want:    []described{{Text: "Is brave"}, {Text: "custom description", Value: "missing_key"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := walkEvent(gameSchema, "trigger = { "+test.trigger+" }")
			got := listDescribed(DescribeConditions(gameSchema, workspace, document, eventBlock), 0)
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("DescribeConditions(%q) (-want +got):\n%s", test.trigger, diff)
			}
		})
	}
}

func TestDescribeTrigger(t *testing.T) {
	gameSchema := makeConditionSchema()
	document := walkEvent(gameSchema, "trigger = { has_trait = brave is_adult = no NOT = { has_trait = shy } }")
	want := []described{
		{Text: "must be true"},
		{Depth: 1, Text: "has trait", Value: "brave", References: []string{"traits:brave"}},
		{Text: "must be false", Refused: true},
		{Depth: 1, Text: "is adult", Refused: true},
		{Depth: 1, Text: "has trait", Value: "shy", Refused: true, References: []string{"traits:shy"}},
	}
	if diff := cmp.Diff(want, listDescribed(DescribeTrigger(gameSchema, testWorkspace{}, document, event), 0)); diff != "" {
		t.Errorf("DescribeTrigger() (-want +got):\n%s", diff)
	}
}

func TestDescribeBlock(t *testing.T) {
	gameSchema := makeConditionSchema()
	workspace := testWorkspace{localizations: map[string]string{"opt": "Accept"}}
	// The block asked about is the first inside immediate, or the option itself.
	tests := []struct {
		name      string
		text      string
		statement int32
		want      []described
	}{
		{
			name:      "branch",
			text:      "immediate = { if = { limit = { has_trait = brave } add_gold = 1 } }",
			statement: eventBlock + 1,
			want: []described{
				{Text: "if"},
				{Depth: 1, Text: "has trait", Value: "brave", References: []string{"traits:brave"}},
			},
		},
		{
			name:      "weighted_branch",
			text:      "immediate = { random_list = { 10 = { modifier = { add = 5 } add_gold = 1 } } }",
			statement: eventBlock + 2,
			want:      []described{{Text: "weight", Value: "10± in random_list"}},
		},
		{
			name:      "list",
			text:      "immediate = { every_courtier = { limit = { has_trait = brave } add_gold = 1 } }",
			statement: eventBlock + 1,
			want: []described{
				{Text: "for", Value: "every_courtier"},
				{Text: "where"},
				{Depth: 1, Text: "has trait", Value: "brave", References: []string{"traits:brave"}},
			},
		},
		{
			name:      "event_target",
			text:      "immediate = { father = { add_gold = 1 } }",
			statement: eventBlock + 1,
			want:      []described{{Text: "for", Value: "father"}},
		},
		{
			name:      "option",
			text:      "option = { name = opt add_gold = 1 }",
			statement: eventBlock,
			want:      []described{{Text: "option “Accept” chosen"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := walkEvent(gameSchema, test.text)
			got := listDescribed(DescribeBlock(gameSchema, workspace, document, test.statement), 0)
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("DescribeBlock(%q) (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestDescribeDelay(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: "x = { id = a.1 days = { 10 30 } }", want: "10–30 days"},
		{text: "x = { id = a.1 days = 1 }", want: "1 day"},
		{text: "x = { id = a.1 delay = { months = 2 } }", want: "2 months"},
		{text: "x = { id = a.1 }"},
	}

	for _, test := range tests {
		if got := DescribeDelay(jomini.Parse(test.text), 1); got != test.want {
			t.Errorf("DescribeDelay(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestListVariants(t *testing.T) {
	gameSchema := makeConditionSchema()
	document := walkEvent(gameSchema,
		"desc = { first_valid = { triggered_desc = { trigger = { has_trait = brave } desc = d1 } desc = d2 } desc = d3 }")
	got := ListVariants(gameSchema, testWorkspace{}, document, eventBlock)

	braveOnly := []Condition{{Text: "has trait", Value: "brave", Line: 2}}
	want := []VariantGroup{
		{
			Description: "Shows the first text inside it whose trigger holds.", Conjunction: "or else",
			Variants: []Variant{{Key: "d1", Line: 2, When: braveOnly}, {Key: "d2", Line: 2}},
		},
		{Variants: []Variant{{Key: "d3", Line: 2}}},
	}
	ignored := cmp.FilterPath(func(path cmp.Path) bool { return path.Last().String() == ".References" }, cmp.Ignore())
	if diff := cmp.Diff(want, got, ignored); diff != "" {
		t.Errorf("ListVariants() (-want +got):\n%s", diff)
	}
}

func TestDescribeDefinitionText(t *testing.T) {
	gameSchema := makeConditionSchema()
	workspace := testWorkspace{
		localizations: map[string]string{
			"e.1.t": "The $who$ Feast", "who": "Grand", "brave": "Brave", "fill.t": "[GetName]",
			"activity_desc": "A gathering.",
		},
		winners: map[string]string{"events:e.1": "e.1 = { title = e.1.t }", "events:fill": "fill = { title = fill.t }"},
	}
	tests := []struct {
		database string
		key      string
		textKey  string
		want     string
	}{
		{database: "events", key: "e.1", textKey: schema.TitleKey, want: "The Grand Feast"},
		{database: "traits", key: "brave", textKey: schema.TitleKey, want: "Brave"},
		{database: "events", key: "fill", textKey: schema.TitleKey},
		{database: "decisions", key: "activity", textKey: schema.DescriptionKey, want: "A gathering."},
		{database: "traits", key: "shy", textKey: schema.TitleKey},
	}

	for _, test := range tests {
		got := DescribeDefinitionText(gameSchema, workspace, test.database, test.key, test.textKey)
		if got != test.want {
			t.Errorf("DescribeDefinitionText(%q, %q, %q) = %q, want %q", test.database, test.key, test.textKey, got,
				test.want)
		}
	}
}

func TestDescribeNumber(t *testing.T) {
	plain := NumberStyle{Decimals: PlainDecimals}
	tests := []struct {
		number float64
		style  NumberStyle
		want   string
	}{
		{number: 4500, style: plain, want: "4,500"},
		{number: 0.25, style: plain, want: "0.25"},
		{number: 0.001, style: plain, want: "0.001"},
		{number: -1234567.5, style: plain, want: "-1,234,567.5"},
		{number: 0.25, style: NumberStyle{Percent: true, Signed: true}, want: "+25%"},
		{number: -3, style: NumberStyle{Signed: true}, want: "-3"},
		{number: 12.5, style: NumberStyle{Decimals: 1, Suffix: " years"}, want: "12.5 years"},
	}

	for _, test := range tests {
		if got := DescribeNumber(test.number, test.style); got != test.want {
			t.Errorf("DescribeNumber(%v, %+v) = %q, want %q", test.number, test.style, got, test.want)
		}
	}
}

func TestParseNumberStyle(t *testing.T) {
	tests := []struct {
		suffix string
		want   NumberStyle
	}{
		{suffix: "2%", want: NumberStyle{Decimals: 2, Suffix: "%"}},
		{suffix: "=0", want: NumberStyle{Signed: true}},
		{suffix: "U"},
	}

	for _, test := range tests {
		if got := ParseNumberStyle(test.suffix); got != test.want {
			t.Errorf("ParseNumberStyle(%q) = %+v, want %+v", test.suffix, got, test.want)
		}
	}
}

func TestDescribeModifier(t *testing.T) {
	gameSchema := &schema.Schema{Game: game.CK3}
	workspace := testWorkspace{
		localizations: map[string]string{"MOD_YEARS": " years", "MOD_MARKUP": " [GetValue]"},
		winners: map[string]string{
			"modifier_definition_formats:monthly_prestige": "monthly_prestige = { decimals = 1 }",
			"modifier_definition_formats:stress_gain_mult": "stress_gain_mult = { percent = yes color = bad }",
			"modifier_definition_formats:reign":            "reign = { suffix = MOD_YEARS no_difference_sign = yes color = neutral }",
			"modifier_definition_formats:marked":           "marked = { suffix = MOD_MARKUP already_percent = yes }",
		},
	}
	tests := []struct {
		key      string
		number   float64
		want     string
		wantTone Tone
	}{
		{key: "monthly_prestige", number: 0.26, want: "+0.3", wantTone: ToneGain},
		{key: "monthly_prestige", number: -2, want: "-2", wantTone: ToneLoss},
		{key: "stress_gain_mult", number: 0.1, want: "+10%", wantTone: ToneLoss},
		{key: "reign", number: 5, want: "5 years"},
		{key: "marked", number: 5, want: "+5%", wantTone: ToneGain},
		{key: "unformatted", number: 1.255, want: "1.25"},
	}

	for _, test := range tests {
		got, tone := DescribeModifier(gameSchema, workspace, test.key, test.number)
		if got != test.want || tone != test.wantTone {
			t.Errorf("DescribeModifier(%q, %v) = %q, %q, want %q, %q", test.key, test.number, got, tone, test.want,
				test.wantTone)
		}
	}
}

func TestDescribeModifierTitle(t *testing.T) {
	gameSchema := &schema.Schema{Game: game.CK3}
	workspace := testWorkspace{
		localizations: map[string]string{"MOD_HOLDING_FORT_LEVEL": "Fort Level", "MOD_MONTHLY_PRESTIGE": "Monthly Prestige"},
		winners: map[string]string{
			"modifier_definition_formats:fort_level": "fort_level = { prefix = MOD_HOLDING_FORT_LEVEL_PREFIX }",
		},
	}
	tests := []struct {
		key  string
		want string
	}{
		{key: "fort_level", want: "Fort Level"},
		{key: "monthly_prestige", want: "Monthly Prestige"},
		{key: "unnamed"},
	}

	for _, test := range tests {
		if got := DescribeModifierTitle(gameSchema, workspace, test.key); got != test.want {
			t.Errorf("DescribeModifierTitle(%q) = %q, want %q", test.key, got, test.want)
		}
	}
}

func TestDescribeDays(t *testing.T) {
	tests := []struct {
		days float64
		want string
	}{
		{days: 730, want: "2 years"},
		{days: 30, want: "1 month"},
		{days: 45, want: "45 days"},
		{days: 1, want: "1 day"},
		{days: 0.5, want: "0.5 days"},
	}

	for _, test := range tests {
		if got := DescribeDays(test.days); got != test.want {
			t.Errorf("DescribeDays(%v) = %q, want %q", test.days, got, test.want)
		}
	}
}

func TestDescribeDate(t *testing.T) {
	gameSchema := &schema.Schema{Game: game.CK3}
	english := testWorkspace{localizations: map[string]string{"CW_DATE_September": "September"}}
	german := testWorkspace{localizations: map[string]string{
		"CW_DATE_September": "September", "DATE_FORMATTING_LONG": "$DAY$. $MONTH$ $YEAR$",
	}}
	calendar := Calendar{Eras: []Era{{Name: "BC", Year: -10000}, {Name: "AD", Year: 1}}}
	months := Calendar{Months: []string{"I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII"}}
	tests := []struct {
		workspace testWorkspace
		date      jomini.GameDate
		calendar  Calendar
		want      string
	}{
		{workspace: english, date: jomini.GameDate{Year: 1066, Month: 9, Day: 15}, want: "15 September, 1066"},
		{workspace: english, date: jomini.GameDate{Year: 1066, Month: 9}, calendar: calendar, want: "September, 1066 AD"},
		{workspace: german, date: jomini.GameDate{Year: 1066, Month: 9, Day: 15}, want: "15. September 1066"},
		{workspace: english, date: jomini.GameDate{Year: 867, Month: 1, Day: 1}, calendar: months, want: "1 I, 867"},
		{workspace: testWorkspace{}, date: jomini.GameDate{Year: 1, Month: 2, Day: 3}, want: "3 February, 1"},
	}

	for _, test := range tests {
		if got := DescribeDate(gameSchema, test.workspace, test.date, test.calendar); got != test.want {
			t.Errorf("DescribeDate(%+v, %+v) = %q, want %q", test.date, test.calendar, got, test.want)
		}
	}
}

func TestToRoman(t *testing.T) {
	tests := []struct {
		number int
		want   string
	}{
		{number: 4, want: "IV"},
		{number: 14, want: "XIV"},
		{number: 59, want: "LIX"},
		{number: 60, want: "60"},
		{number: 0, want: "0"},
	}

	for _, test := range tests {
		if got := ToRoman(test.number); got != test.want {
			t.Errorf("ToRoman(%d) = %q, want %q", test.number, got, test.want)
		}
	}
}

// A testWorkspace answers the words' lookups from texts a test gives.
type testWorkspace struct {
	localizations map[string]string

	// winners holds the script of the copy the game keeps of each definition, by database:key.
	winners map[string]string
}

func (w testWorkspace) LookupLocalization(key string) (string, bool) {
	text, ok := w.localizations[key]

	return text, ok
}

func (w testWorkspace) LookupWinner(database, key string) (*jomini.Tree, int32, bool) {
	script, ok := w.winners[database+":"+key]
	if !ok {
		return nil, 0, false
	}

	return jomini.Parse(script), 1, true
}

// A described is what a test reads of one condition, at its depth below the first.
type described struct {
	Depth      int
	Prefix     string
	Subject    string
	Text       string
	Value      string
	Scope      bool
	Refused    bool
	References []string
}

func listDescribed(conditions []Condition, depth int) []described {
	var all []described
	for _, condition := range conditions {
		line := described{
			Depth: depth, Prefix: condition.Prefix, Subject: condition.Subject, Text: condition.Text,
			Value: condition.Value, Scope: condition.Scope, Refused: condition.Refused,
		}
		for _, reference := range condition.References {
			line.References = append(line.References, reference.ToID())
		}

		all = append(all, line)
		all = append(all, listDescribed(condition.Conditions, depth+1)...)
	}

	return all
}

// makeConditionSchema returns the walk's CK3 schema with a few more triggers and an event's
// description declared.
func makeConditionSchema() *schema.Schema {
	gameSchema := makeWalkSchema()
	gameSchema.Concepts = "game_concepts"
	triggers := gameSchema.Databases[schema.DumpTriggers]
	for _, definition := range []*schema.Definition{
		{Key: "is_adult"}, {Key: "gold"}, {Key: "exists"}, {Key: "custom_tooltip"}, {Key: "custom_description"},
		{Key: "any_courtier", Iterates: true},
	} {
		definition.Database = schema.DumpTriggers
		triggers.Definitions[definition.Key] = definition
	}

	gameSchema.Databases["events"].Field.Children["desc"] = &schema.Field{
		Source: schema.SourceRows, Facts: schema.Facts{Shape: schema.Fact[schema.Shape]{Value: schema.ShapeDescription, Source: schema.SourceRows}},
	}

	return gameSchema
}

// The statements of the event walkEvent walks, and of the first in its block.
const (
	event      int32 = 2
	eventBlock int32 = 3
)

// walkEvent walks an event of the given text, all on the file's second line.
func walkEvent(gameSchema *schema.Schema, text string) *Document {
	script := "namespace = test\ntest.1 = { " + text + " }"
	document := BuildDocument(gameSchema, makeWalkFile("events/test.txt"), files.Text{Text: script}, nil)

	return &document
}
