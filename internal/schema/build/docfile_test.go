package build

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/schema"
)

func TestFindDocDatabase(t *testing.T) {
	folders := []string{"common/traits", "common/buildings", "common/scripted_effects"}
	tests := []struct {
		relativePath  string
		wantDatabase  string
		wantIsPartial bool
		wantOK        bool
	}{
		{relativePath: "common/traits/_traits.info", wantDatabase: "traits", wantOK: true},
		{relativePath: "in_game/common/traits/readme.txt", wantDatabase: "traits", wantOK: true},
		{relativePath: "common/buildings/doc/buildings.md", wantDatabase: "buildings", wantIsPartial: true, wantOK: true},
		{relativePath: "common/_scripted_effects.info", wantDatabase: "scripted_effects", wantOK: true},
		{relativePath: "common/traits/00_example_traits.txt", wantDatabase: "traits", wantOK: true},
		{relativePath: "common/traits/00_traits.txt"},
		{relativePath: "common/nothing/_nothing.info"},
	}

	for _, test := range tests {
		database, isPartial, ok := findDocDatabase(test.relativePath, folders)
		if database != test.wantDatabase || isPartial != test.wantIsPartial || ok != test.wantOK {
			t.Errorf("findDocDatabase(%q) = %q, %t, %t, want %q, %t, %t", test.relativePath, database, isPartial, ok,
				test.wantDatabase, test.wantIsPartial, test.wantOK)
		}
	}
}

func TestParseDocFile(t *testing.T) {
	tests := []struct {
		name         string
		relativePath string
		text         string
		keyPath      string
		want         schema.Facts
	}{
		{
			name: "commented_out_template", relativePath: "x/readme.txt",
			text:    "#<advance ID> = {\n#\tage = <age>\t\t# Determines in which age this advance is available\n#}\n",
			keyPath: "age",
			want: schema.Facts{
				Description: docText("Determines in which age this advance is available"), Cause: schema.CauseUnknownLine,
			},
		},
		{
			name: "markdown_with_alternatives", relativePath: "x/x.md",
			text: "# Reference\nA building of a state.\n\nexample = {\n\tbuildable = yes/no # can this building be built? " +
				"default yes\n}\n",
			keyPath: "buildable",
			want: schema.Facts{
				Value: docFact(schema.Expected{ValueType: schema.ValueTypeBoolean}), Default: docText("yes"),
				Description: docText("can this building be built? default yes"),
			},
		},
		{
			name: "value_list", relativePath: "x/_x.info",
			text:    "key = {\n\tcategory = common # the category\n}\n# Possible values:\n# - common (default)\n# - skilled\n",
			keyPath: "category",
			want: schema.Facts{
				Value:   docFact(schema.Expected{ValueType: schema.ValueTypeChoice, Choices: []string{"common", "skilled"}}),
				Default: docText("common"), Description: docText("the category"),
			},
		},
		{
			name: "comment_run_above", relativePath: "x/_x.info",
			text:    "key = {\n\t# full path to the icon. Required, an error is logged if missing\n\ticon = \"gfx/x.dds\"\n}\n",
			keyPath: "icon",
			want: schema.Facts{
				Value:       docFact(schema.Expected{ValueType: schema.ValueTypeText}),
				Required:    schema.Fact[schema.Requirement]{Value: schema.RequirementAlways, Source: schema.SourceDocFiles},
				Description: docText("full path to the icon. Required, an error is logged if missing"),
			},
		},
		{
			name: "number_key", relativePath: "x/_x.info",
			text:    "key = {\n\tranks = {\n\t\t1 = {\n\t\t\tmen_at_arms = x # the men at arms\n\t\t}\n\t}\n}\n",
			keyPath: "ranks/<number>/men_at_arms",
			want:    schema.Facts{Description: docText("the men at arms")},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, readDocField(t, test.relativePath, test.text, test.keyPath)); diff != "" {
				t.Errorf("parseDocFile() at %s mismatch (-want +got):\n%s", test.keyPath, diff)
			}
		})
	}
}

func TestParseDocFile_HeaderLines(t *testing.T) {
	tests := []struct {
		name         string
		relativePath string
		text         string
		keyPath      string
		want         schema.Facts
	}{
		{
			name: "brief_header", relativePath: "x/_x.info",
			text: "# ### Brief: cooldown ( duration, optional )\n# How long until it can be taken again.\n" +
				"# Default: 0\ncooldown = { days = 10 }\n",
			keyPath: "cooldown",
			want: schema.Facts{
				Required:    schema.Fact[schema.Requirement]{Value: schema.RequirementOptional, Source: schema.SourceDocFiles},
				Default:     docText("0"),
				Description: docText("How long until it can be taken again."), Cause: schema.CauseUnknownLine,
			},
		},
		{
			name: "key_and_text", relativePath: "x/readme.txt",
			text:    "# fire_only_once: yes/no - whether the disaster can occur again\n",
			keyPath: "fire_only_once",
			want: schema.Facts{
				Value:       docFact(schema.Expected{ValueType: schema.ValueTypeBoolean}),
				Description: docText("yes/no - whether the disaster can occur again"),
			},
		},
		{
			name: "placeholder_opening_a_bullet", relativePath: "x/readme.txt",
			text:    "# - allow: <trigger> can the building be built (root = location)\n",
			keyPath: "allow",
			want: schema.Facts{
				Value:       docFact(schema.Expected{ValueType: schema.ValueTypeBlock}),
				Shape:       schema.Fact[schema.Shape]{Value: schema.ShapeTriggers, Source: schema.SourceDocFiles},
				Description: docText("can the building be built (root = location)"),
			},
		},
		{
			name: "header_heads_a_nested_statement", relativePath: "x/_x.info",
			text:    "key = {\n\toption = {\n\t\t# ### Brief: weight ( int )\n\t\tweight = 1\n\t}\n}\n",
			keyPath: "option/weight",
			want:    schema.Facts{Value: docFact(schema.Expected{ValueType: schema.ValueTypeNumber})},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, readDocField(t, test.relativePath, test.text, test.keyPath)); diff != "" {
				t.Errorf("parseDocFile() at %s mismatch (-want +got):\n%s", test.keyPath, diff)
			}
		})
	}
}

func TestParseDocFile_Description(t *testing.T) {
	text := "# Reference\nA building of a state.\n\nexample = {\n\tgroup = x\n}\nroot = character\n"
	reader, ok := parseDocFile(makeSchema(), text, "x/x.md", schema.Declaration{})
	if !ok {
		t.Fatalf("parseDocFile(%q) read no doc file", text)
	}

	if got := strings.Join(reader.description, " "); got != "A building of a state." {
		t.Errorf("parseDocFile(%q) described the database as %q, want %q", text, got, "A building of a state.")
	}

	if reader.root.Cause != schema.CauseDocFileScope {
		t.Errorf("parseDocFile(%q) kept the cause %q, want %q", text, reader.root.Cause, schema.CauseDocFileScope)
	}
}

func TestParseDocFile_DataFile(t *testing.T) {
	text := "a = 1\nb = 2\nc = { d = 3 }\n"
	if _, ok := parseDocFile(makeSchema(), text, "x/00_example_templates.txt", schema.Declaration{}); ok {
		t.Errorf("parseDocFile(%q) read a data file named as a doc file as one", text)
	}
}

// readDocField parses a doc file's text and returns the facts of the field it writes at a key
// path.
func readDocField(t *testing.T, relativePath, text, keyPath string) schema.Facts {
	t.Helper()

	reader, ok := parseDocFile(makeSchema(), text, relativePath, schema.Declaration{})
	if !ok {
		t.Fatalf("parseDocFile(%q) read no doc file", text)
	}

	field := reader.root
	for key := range strings.SplitSeq(keyPath, "/") {
		if field = field.Children[key]; field == nil {
			t.Fatalf("parseDocFile(%q) wrote no field at %s", text, keyPath)
		}
	}

	return field.Facts
}

func docFact(expected schema.Expected) schema.Fact[schema.Expected] {
	return schema.Fact[schema.Expected]{Value: expected, Source: schema.SourceDocFiles}
}

func docText(text string) schema.Fact[string] {
	return schema.Fact[string]{Value: text, Source: schema.SourceDocFiles}
}
