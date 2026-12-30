package facts

import (
	"slices"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
)

type testDatabase struct {
	Name        string
	Placeholder string
	Also        []string
	Win         struct {
		Keep string
		Once []string
	}
	Source Source `yaml:"-"`
}

func (d *testDatabase) SetSource(src Source) {
	d.Source.SetSource(src)
}

type testDefaults struct {
	Keep        string
	ModesFolder string `yaml:"modes_folder"`
	Source      Source `yaml:"-"`
}

func (d *testDefaults) SetSource(src Source) {
	d.Source.SetSource(src)
}

type testLabel struct {
	Name  string
	Label string
	Icon  string
	Color int
}

type testCheckRow struct {
	Code               string            `yaml:"code"`
	Title              string            `yaml:"title"`
	Description        string            `yaml:"description"`
	Severity           Severity          `yaml:"severity"`
	DependencySeverity Severity          `yaml:"dependency_severity"`
	Topic              string            `yaml:"topic"`
	Question           string            `yaml:"question"`
	HealthOnly         bool              `yaml:"health_only"`
	Sentence           string            `yaml:"sentence"`
	ElsewhereSentence  string            `yaml:"elsewhere_sentence"`
	MergedSentence     string            `yaml:"merged_sentence"`
	Doubt              string            `yaml:"doubt"`
	Advice             string            `yaml:"advice"`
	ParseErrors        map[string]string `yaml:"parse_errors"`
	Fix                struct {
		Label   string `yaml:"label"`
		IsGuess bool   `yaml:"is_guess"`
	} `yaml:"fix"`
}

type testSeverityRow struct {
	Key      Severity `yaml:"key"`
	Label    string   `yaml:"label"`
	Icon     string   `yaml:"icon"`
	Color    string   `yaml:"color"`
	Noun     string   `yaml:"noun"`
	Nouns    string   `yaml:"nouns"`
	Counts   bool     `yaml:"counts"`
	Fix      bool     `yaml:"fix"`
	Sentence string   `yaml:"sentence"`
}

type testTopicRow struct {
	Key   string `yaml:"key"`
	Label string `yaml:"label"`
}

const (
	testCK3File = "ck3.yaml"
	testTraits  = "traits"
)

func newTestFS(shared, game string) *store {
	files := fstest.MapFS{
		testCK3File: &fstest.MapFile{Data: []byte(game)},
	}
	if shared != "" {
		files[sharedFile] = &fstest.MapFile{Data: []byte(shared)}
	}

	return newStore(files)
}

func TestGames(t *testing.T) {
	want := []string{"ck3", "eu5", "vic3"}
	if got := Games(); !slices.Equal(got, want) {
		t.Errorf("Games() = %q, want %q", got, want)
	}
}

func TestGames_OfFiles(t *testing.T) {
	folder := fstest.MapFS{"vic3.yaml": {}, sharedFile: {}, appFile: {}, testCK3File: {}}

	want := []string{"ck3", "vic3"}
	if got := newStore(folder).games(); !slices.Equal(got, want) {
		t.Errorf("games() = %q, want %q", got, want)
	}
}

func TestRows_List(t *testing.T) {
	text := `databases:
  - name: traits
    by: doc

  - name: events
    by: seen
`

	got, err := rows[testDatabase](newTestFS("", text), "ck3", "databases")
	if err != nil {
		t.Fatalf("rows() returned error: %v", err)
	}

	want := []testDatabase{
		{
			Name:   testTraits,
			Source: Source{Kind: SourceFacts, Certainty: CertaintyCertain},
		},
		{
			Name: "events",
			Source: Source{
				Kind:      SourceFacts,
				Certainty: CertaintyPossible,
				Doubt:     "counted in vanilla",
			},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rows() mismatch (-want +got):\n%s", diff)
	}
}

func TestRows_MergeSharedAndGame(t *testing.T) {
	shared := `databases:
  - name: events
    placeholder: EVENT
    win:
      keep: last
      once: [trigger]
    by: wiki
`
	game := `databases:
  - name: events
    win:
      keep: priority
    by: doc
`

	got, err := rows[testDatabase](newTestFS(shared, game), "ck3", "databases")
	if err != nil {
		t.Fatalf("rows() merge error: %v", err)
	}

	want := []testDatabase{
		{
			Name:        "events",
			Placeholder: "EVENT",
			Win: struct {
				Keep string
				Once []string
			}{Keep: "priority", Once: []string{"trigger"}},
			Source: Source{Kind: SourceFacts, Certainty: CertaintyCertain},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rows() merge mismatch (-want +got):\n%s", diff)
	}
}

func TestRows_OneMapping(t *testing.T) {
	const (
		shared = "overlay:\n  keep: last\n  by: wiki\n"
		game   = "overlay:\n  modes_folder: in_game/common\n  by: doc\n"
	)

	got, err := rows[testDefaults](newTestFS(shared, game), "ck3", "overlay")
	if err != nil {
		t.Fatalf("rows() mapping error: %v", err)
	}

	want := []testDefaults{{
		Keep:        "last",
		ModesFolder: "in_game/common",
		Source:      Source{Kind: SourceFacts, Certainty: CertaintyCertain},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rows() mapping mismatch (-want +got):\n%s", diff)
	}
}

func TestRows_CompactSectionAndNames(t *testing.T) {
	text := "databases:\r\n  by: doc\r\n  rows:\r\n    - {names: [traits, skills], placeholder: SKILL}\r\n    - {name: events, by: seen}\r\n"

	got, err := rows[testDatabase](newTestFS("", text), "ck3", "databases")
	if err != nil {
		t.Fatalf("rows() compact error: %v", err)
	}

	want := []testDatabase{
		{
			Name:        testTraits,
			Placeholder: "SKILL",
			Source:      Source{Kind: SourceFacts, Certainty: CertaintyCertain},
		},
		{
			Name:        "skills",
			Placeholder: "SKILL",
			Source:      Source{Kind: SourceFacts, Certainty: CertaintyCertain},
		},
		{
			Name: "events",
			Source: Source{
				Kind:      SourceFacts,
				Certainty: CertaintyPossible,
				Doubt:     "counted in vanilla",
			},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rows() compact mismatch (-want +got):\n%s", diff)
	}
}

func TestRows_ValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{name: "missing_by", yaml: "databases:\n  - name: traits\n"},
		{name: "empty_row_by", yaml: "databases:\n  by: doc\n  rows:\n    - {name: traits, by: \"\"}\n"},
		{name: "empty_section_by", yaml: "databases:\n  by: \"\"\n  rows:\n    - {name: traits}\n"},
		{name: "unknown_by", yaml: "databases:\n  - name: traits\n    by: rumor\n"},
		{name: "unknown_field", yaml: "databases:\n  - name: traits\n    bogus: 1\n    by: doc\n"},
		{name: "duplicate_section", yaml: "databases:\n  - name: traits\n    by: doc\ndatabases:\n  - name: x\n    by: doc\n"},
		{name: "null_names", yaml: "databases:\n  by: doc\n  rows:\n    - {names: null}\n"},
		{name: "empty_names", yaml: "databases:\n  by: doc\n  rows:\n    - {names: []}\n"},
		{name: "both_name_and_names", yaml: "databases:\n  by: doc\n  rows:\n    - {name: a, names: [b]}\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := rows[testDatabase](newTestFS("", test.yaml), "ck3", "databases"); err == nil {
				t.Errorf("rows(%s) = nil error, want error", test.name)
			}
		})
	}
}

func TestApp(t *testing.T) {
	fsys := fstest.MapFS{
		appFile:     &fstest.MapFile{Data: []byte("labels:\n  - name: traits\n    label: Traits\n    icon: star\n")},
		testCK3File: &fstest.MapFile{Data: []byte("labels:\n  - name: traits\n    color: 3\n")},
	}

	got, err := app[testLabel](newStore(fsys), "ck3", "labels")
	if err != nil {
		t.Fatalf("app() error: %v", err)
	}

	want := []testLabel{{Name: testTraits, Label: "Traits", Icon: "star", Color: 3}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("app() mismatch (-want +got):\n%s", diff)
	}
}

func TestApp_EmbeddedTables(t *testing.T) {
	checks, err := App[testCheckRow]("", "checks")
	if err != nil {
		t.Fatalf("App(checks) error: %v", err)
	}

	if len(checks) == 0 {
		t.Fatal("App(checks) returned 0 rows")
	}

	severities, err := App[testSeverityRow]("", "severities")
	if err != nil {
		t.Fatalf("App(severities) error: %v", err)
	}

	if len(severities) != 4 {
		t.Errorf("len(severities) = %d, want 4", len(severities))
	}

	topics, err := App[testTopicRow]("", "topics")
	if err != nil {
		t.Fatalf("App(topics) error: %v", err)
	}

	if len(topics) != 7 {
		t.Errorf("len(topics) = %d, want 7", len(topics))
	}
}

func TestHash(t *testing.T) {
	for _, game := range Games() {
		if got := Hash(game); got == 0 {
			t.Errorf("Hash(%q) = 0, want non-zero", game)
		}
	}

	if got := Hash("unknown"); got != 0 {
		t.Errorf("Hash(unknown) = %d, want 0", got)
	}
}

func TestCapSeverity(t *testing.T) {
	tests := []struct {
		checkSeverity Severity
		src           Source
		want          Severity
	}{
		{checkSeverity: SeverityCritical, src: Source{Kind: SourceDumps, Certainty: CertaintyCertain}, want: SeverityCritical},
		{checkSeverity: SeverityError, src: Source{Kind: SourceDocs, Certainty: CertaintyCertain}, want: SeverityWarning},
		{checkSeverity: SeverityError, src: Source{Kind: SourceFacts, Certainty: CertaintyPossible}, want: SeverityInfo},
		{checkSeverity: SeverityWarning, src: Source{Kind: SourceDemoted}, want: SeverityInfo},
	}

	for _, test := range tests {
		if got := CapSeverity(test.checkSeverity, test.src); got != test.want {
			t.Errorf("CapSeverity(%q, %+v) = %q, want %q", test.checkSeverity, test.src, got, test.want)
		}
	}
}
