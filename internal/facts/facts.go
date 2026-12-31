// Package facts reads PMT's hand-written game facts and app text tables from embedded YAML files.
//
// Each game folder (ck3, vic3, eu5) overlays shared/ across four files: script.yaml, types.yaml,
// databases.yaml and load_order.yaml. Decoding the game file onto the shared struct merges entries
// and fields by name while preserving file order. shared/groups.yaml holds the groups each game's
// databases are listed in, and pmt.yaml the check definitions and UI labels.
//
// # Robustness
//
// LoadGame returns an error for an unknown game id. Malformed YAML, a second YAML document,
// unlisted files, unknown or duplicate keys, missing required fields, unknown vocabulary words,
// unparseable type/key/keep/relation/picture/color expressions and unresolved block, enum or group
// references return errors naming the file and line.
package facts

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
)

const (
	sharedDir     = "shared"
	scriptFile    = "script.yaml"
	typesFile     = "types.yaml"
	databasesFile = "databases.yaml"
	loadOrderFile = "load_order.yaml"
	groupsFile    = "groups.yaml"
	pmtFile       = "pmt.yaml"
)

//go:embed shared/*.yaml ck3/*.yaml vic3/*.yaml eu5/*.yaml pmt.yaml
var embedded embed.FS

var embeddedStore = newStore(embedded)

// SourceKind names where a fact about the language came from. Zero means unset.
type SourceKind uint8

// SourceKind values are ordered from highest authority to lowest.
const (
	SourceFacts SourceKind = iota + 1
	SourceDumps
	SourceDocs
	SourceCounted
	SourceDemoted
)

// Certainty states how sure a source makes a fact. Zero is CertaintyUnknown.
type Certainty uint8

// Certainty values are ordered from least sure to certain.
const (
	CertaintyUnknown Certainty = iota
	CertaintyPossible
	CertaintyLikely
	CertaintyCertain
)

// Severity names how a diagnostic is shown.
type Severity string

// The four diagnostic severities, ordered from worst to mildest by Rank.
const (
	SeverityCritical Severity = "critical"
	SeverityError    Severity = "error"
	SeverityWarning  Severity = "warning"
	SeverityInfo     Severity = "info"
)

// Rank returns s's severity rank from 4 (critical) down to 1 (info), or 0 when unknown.
func (s Severity) Rank() int {
	switch s {
	case SeverityCritical:
		return 4
	case SeverityError:
		return 3
	case SeverityWarning:
		return 2
	case SeverityInfo:
		return 1
	}

	return 0
}

// Source records where a language fact came from and how sure it is.
type Source struct {
	Kind      SourceKind
	Certainty Certainty
}

// Certain is the source for a fact known with certainty from PMT's own rules or facts files.
var Certain = Source{Kind: SourceFacts, Certainty: CertaintyCertain}

// Observed is the source for a fact observed from script with no authoritative claim.
var Observed = Source{Kind: SourceFacts, Certainty: CertaintyPossible}

// SetSource sets s to other when s is unset or other outranks s.
func (s *Source) SetSource(other Source) {
	if other.Outranks(*s) {
		*s = other
	}
}

// Outranks reports whether s has higher authority than other.
func (s Source) Outranks(other Source) bool {
	if s.Kind == 0 {
		return false
	}

	if other.Kind == 0 {
		return true
	}

	if s.Kind != other.Kind {
		return s.Kind < other.Kind
	}

	return s.Certainty > other.Certainty
}

// CanAccuse reports whether s is firm enough to report a diagnostic above info.
func (s Source) CanAccuse() bool {
	return s.MaxSeverity().Rank() >= SeverityWarning.Rank()
}

// MaxSeverity returns the highest diagnostic severity allowed for a rule backed by s.
func (s Source) MaxSeverity() Severity {
	switch s.Kind {
	case SourceFacts:
		if s.Certainty == CertaintyPossible {
			return SeverityInfo
		}

		if s.Certainty == CertaintyLikely {
			return SeverityWarning
		}

		return SeverityCritical

	case SourceDumps:
		return SeverityCritical

	case SourceDocs:
		return SeverityWarning

	case SourceCounted, SourceDemoted:
		return SeverityInfo
	}

	return SeverityInfo
}

// CapSeverity lowers checkSeverity to at most src.MaxSeverity() when src is set.
func CapSeverity(checkSeverity Severity, src Source) Severity {
	if src.Kind == 0 {
		return checkSeverity
	}

	limit := src.MaxSeverity()
	if limit.Rank() < checkSeverity.Rank() {
		return limit
	}

	return checkSeverity
}

// Named pairs a YAML mapping key with its decoded item and line number in file order.
type Named[T any] struct {
	Name string
	Item T
	Line int
}

// Ordered is a YAML mapping decoded into a slice in file order. Decoding a second YAML mapping
// onto the same Ordered merges entries in place by key.
type Ordered[T any] []Named[T]

// Lookup returns the item named key in o, or false when absent.
func (o Ordered[T]) Lookup(key string) (T, bool) {
	for _, entry := range o {
		if entry.Name == key {
			return entry.Item, true
		}
	}

	var zero T

	return zero, false
}

// ShapeSpec holds the accepts, fields and source rows shared by blocks, script entries and
// databases.
type ShapeSpec struct {
	Accepts Type     `yaml:"accepts"`
	Fields  FieldMap `yaml:"fields"`
	Source  Source   `yaml:"source"`
}

func (s ShapeSpec) statesType() bool {
	return s.Accepts.Set || len(s.Fields) > 0
}

// Block holds what a named block in types.yaml accepts, its fields and its source confidence.
type Block struct {
	ShapeSpec `yaml:",inline"`
}

// Entry holds one entry in script.yaml's conditionals, logical_operators, control_flow, effects,
// triggers, event_targets or widget_properties sections.
type Entry struct {
	ShapeSpec   `yaml:",inline"`
	Description string `yaml:"description"`
}

// Iterator holds one entry in script.yaml's iterators section.
type Iterator struct {
	Entry   `yaml:",inline"`
	Scopes  []string `yaml:"scopes"`
	LeadsTo string   `yaml:"leads_to"`
}

// DataFunction holds one entry in script.yaml's data_functions section.
type DataFunction struct {
	Accepts     Accepts `yaml:"accepts"`
	Description string  `yaml:"description"`
	Source      Source  `yaml:"source"`
}

// ScriptFile holds the merged sections of script.yaml in file order.
type ScriptFile struct {
	Conditionals     Ordered[Entry]        `yaml:"conditionals"`
	LogicalOperators Ordered[Entry]        `yaml:"logical_operators"`
	ControlFlow      Ordered[Entry]        `yaml:"control_flow"`
	Iterators        Ordered[Iterator]     `yaml:"iterators"`
	Effects          Ordered[Entry]        `yaml:"effects"`
	Triggers         Ordered[Entry]        `yaml:"triggers"`
	EventTargets     Ordered[Entry]        `yaml:"event_targets"`
	DataFunctions    Ordered[DataFunction] `yaml:"data_functions"`
	WidgetProperties Ordered[Entry]        `yaml:"widget_properties"`
}

func (s ScriptFile) entrySections() []Ordered[Entry] {
	return []Ordered[Entry]{
		s.Conditionals, s.LogicalOperators, s.ControlFlow,
		s.Effects, s.Triggers, s.EventTargets, s.WidgetProperties,
	}
}

// TypesFile holds the merged named blocks and enums of types.yaml in file order.
type TypesFile struct {
	Blocks Ordered[Block]    `yaml:"blocks"`
	Enums  Ordered[[]string] `yaml:"enums"`
}

// Database holds one merged database entry from databases.yaml.
type Database struct {
	ShapeSpec      `yaml:",inline"`
	Files          StringList        `yaml:"files"`
	Inside         StringList        `yaml:"inside"`
	Key            KeyRule           `yaml:"key"`
	Keep           KeepRule          `yaml:"keep"`
	EntryModes     EntryModesWord    `yaml:"entry_modes"`
	AnyCase        bool              `yaml:"any_case"`
	Label          string            `yaml:"label"`
	Plural         string            `yaml:"plural"`
	Group          string            `yaml:"group"` // "" for that of the database "*"
	Icon           string            `yaml:"icon"`  // "" for its group's
	Color          Color             `yaml:"color"` // "" for its group's
	TitleKey       StringList        `yaml:"title_key"`
	DescriptionKey StringList        `yaml:"description_key"`
	Picture        Pictures          `yaml:"picture"`
	Silhouette     Pictures          `yaml:"silhouette"`
	Painting       Pictures          `yaml:"painting"`
	Subgroup       string            `yaml:"subgroup"`
	Kind           DatabaseKind      `yaml:"kind"`
	Relations      Ordered[Relation] `yaml:"relations"`
	Fires          []string          `yaml:"fires"`
	StartScope     string            `yaml:"start_scope"`
	StartScopes    Ordered[string]   `yaml:"start_scopes"`
	SecondKeysOf   string            `yaml:"second_keys_of"`
	DumpWord       string            `yaml:"dump_word"`
	JoinedFields   []string          `yaml:"joined_fields"`
	SingleFields   []string          `yaml:"single_fields"`
	Skip           []string          `yaml:"skip"`
	Parent         string            `yaml:"parent"`
}

// DatabasesFile holds the top-level databases mapping of databases.yaml.
type DatabasesFile struct {
	Databases Ordered[Database] `yaml:"databases"`
}

// DatabaseGroup holds the icon and the color of one group that databases are listed in.
type DatabaseGroup struct {
	Icon  string `yaml:"icon"`
	Color Color  `yaml:"color"`
}

// GroupsFile holds the sections of groups.yaml: every group, and the names of each game's in the
// order they are shown.
type GroupsFile struct {
	Groups Ordered[DatabaseGroup] `yaml:"groups"`
	Order  Ordered[[]string]      `yaml:"order"`
}

// LoadOrder holds the default copy-selection rule from load_order.yaml.
type LoadOrder struct {
	Line         int      `yaml:"-"`
	Keep         KeepWord `yaml:"keep"`
	EntryModesIn string   `yaml:"entry_modes_in"`
	Source       Source   `yaml:"source"`
}

// EntryMode holds one entry-mode prefix rule from load_order.yaml.
type EntryMode struct {
	Word        string      `yaml:"-"`
	Order       int         `yaml:"-"`
	Does        DoesWord    `yaml:"does"`
	WhenMissing MissingWord `yaml:"when_missing"`
	Source      Source      `yaml:"source"`
}

// Replaces reports whether m replaces an existing definition rather than adding to it.
func (m EntryMode) Replaces() bool {
	return m.Does != "add"
}

// Creates reports whether m creates a definition when none is loaded yet.
func (m EntryMode) Creates() bool {
	return m.WhenMissing == "create"
}

// Optional reports whether m quietly does nothing when no definition is loaded yet.
func (m EntryMode) Optional() bool {
	return m.WhenMissing == "nothing"
}

// Localization holds the localization overlay rules from load_order.yaml.
type Localization struct {
	Line                  int      `yaml:"-"`
	Keep                  KeepWord `yaml:"keep"`
	ReplaceFolders        []string `yaml:"replace_folders"`
	RequiresReplaceFolder bool     `yaml:"requires_replace_folder"`
	Source                Source   `yaml:"source"`
}

// LoadOrderFile holds the merged sections of load_order.yaml.
type LoadOrderFile struct {
	LoadOrder    LoadOrder          `yaml:"load_order"`
	EntryModes   Ordered[EntryMode] `yaml:"entry_modes"`
	Localization Localization       `yaml:"localization"`
}

// GameFacts holds the merged and validated facts of one game across all its YAML files.
type GameFacts struct {
	Game      string
	Script    ScriptFile
	Types     TypesFile
	Groups    Ordered[DatabaseGroup] // in the order they are shown
	Databases Ordered[Database]
	LoadOrder LoadOrderFile
}

// Check is one check entry from pmt.yaml.
type Check struct {
	Code          string   `yaml:"-" json:"code"`
	Label         string   `yaml:"label" json:"label"`
	Description   string   `yaml:"description" json:"description"`
	Message       string   `yaml:"message" json:"message"`
	WhenElsewhere string   `yaml:"when_elsewhere" json:"whenElsewhere,omitempty"`
	WhenSettled   string   `yaml:"when_settled" json:"-"`
	Advice        string   `yaml:"advice" json:"advice"`
	Severity      Severity `yaml:"severity" json:"severity"`
	Topic         string   `yaml:"topic" json:"topic"`
}

// Label is one label entry from pmt.yaml.
type Label struct {
	Label       string `yaml:"label"`
	Plural      string `yaml:"plural"`
	Description string `yaml:"description"`
}

// PMT holds the decoded contents of pmt.yaml.
type PMT struct {
	Checks []Check
	Labels Ordered[Label]
}

// SentenceSegment is one piece of a formatted sentence: plain text, or a value styled by its tag.
type SentenceSegment struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

type store struct {
	fsys fs.FS

	mu    sync.Mutex
	games map[string]*GameFacts
	pmt   *PMT
}

func newStore(fsys fs.FS) *store {
	return &store{fsys: fsys, games: make(map[string]*GameFacts)}
}

// Games returns the identifiers of all games with an embedded facts folder, sorted.
func Games() []string {
	return embeddedStore.listGames()
}

// LoadGame returns the merged and validated facts for gameID.
func LoadGame(gameID string) (*GameFacts, error) {
	return embeddedStore.loadGame(gameID)
}

// LoadPMT returns the decoded checks and labels from pmt.yaml.
func LoadPMT() (*PMT, error) {
	return embeddedStore.loadPMT()
}

func (s *store) listGames() []string {
	entries, err := fs.ReadDir(s.fsys, ".")
	if err != nil {
		return nil
	}

	var list []string
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != sharedDir {
			list = append(list, entry.Name())
		}
	}

	slices.Sort(list)

	return list
}

func (s *store) hasGame(gameID string) bool {
	if gameID == "" || gameID == sharedDir || strings.ContainsAny(gameID, "/\\.") {
		return false
	}

	info, err := fs.Stat(s.fsys, gameID)

	return err == nil && info.IsDir()
}

func (s *store) loadGame(gameID string) (*GameFacts, error) {
	if !s.hasGame(gameID) {
		return nil, fmt.Errorf("unknown game %q", gameID)
	}

	s.mu.Lock()
	cached := s.games[gameID]
	s.mu.Unlock()

	if cached != nil {
		return cached, nil
	}

	loaded, err := decodeGame(s.fsys, gameID)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.games[gameID] = loaded
	s.mu.Unlock()

	return loaded, nil
}

func (s *store) loadPMT() (*PMT, error) {
	s.mu.Lock()
	cached := s.pmt
	s.mu.Unlock()

	if cached != nil {
		return cached, nil
	}

	loaded, err := decodePMT(s.fsys, pmtFile)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.pmt = loaded
	s.mu.Unlock()

	return loaded, nil
}

var (
	pmtData = sync.OnceValue(func() *PMT {
		loaded, _ := LoadPMT()
		if loaded == nil {
			return &PMT{}
		}

		return loaded
	})
	checksByCode = sync.OnceValue(func() map[string]Check {
		rows := pmtData().Checks
		byCode := make(map[string]Check, len(rows))
		for _, row := range rows {
			byCode[row.Code] = row
		}

		return byCode
	})
	labelsByKey = sync.OnceValue(func() map[string]Label {
		rows := pmtData().Labels
		byKey := make(map[string]Label, len(rows))
		for _, row := range rows {
			byKey[row.Name] = row.Item
		}

		return byKey
	})
)

// ListChecks returns every check from pmt.yaml in file order, for reading only.
func ListChecks() []Check {
	return pmtData().Checks
}

// LookupCheck returns the check with the given code, or false if none exists.
func LookupCheck(code string) (Check, bool) {
	row, ok := checksByCode()[code]

	return row, ok
}

// ListLabels returns every label in pmt.yaml whose key begins with prefix, in file order, with
// prefix stripped from each item's Name.
func ListLabels(prefix string) []Named[Label] {
	var matched []Named[Label]
	for _, row := range pmtData().Labels {
		if rest, ok := strings.CutPrefix(row.Name, prefix); ok {
			row.Name = rest
			matched = append(matched, row)
		}
	}

	return matched
}

// LookupLabel returns the label for key (such as "winner_reason.last"), or false if none exists.
func LookupLabel(key string) (Label, bool) {
	row, ok := labelsByKey()[key]

	return row, ok
}

// CountPlaceholders counts the {...} placeholders in a sentence template.
func CountPlaceholders(template string) int {
	count := 0
	for rest := template; rest != ""; {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}

		closeIdx := strings.IndexByte(rest[open+1:], '}')
		if closeIdx < 0 {
			break
		}

		count++
		rest = rest[open+1+closeIdx+1:]
	}

	return count
}

// FormatSegments splits a sentence template with positional {...} placeholders into styled
// segments.
func FormatSegments(template string, args ...string) []SentenceSegment {
	var segments []SentenceSegment
	argIdx := 0
	rest := template
	for rest != "" {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			segments = append(segments, SentenceSegment{Text: rest})

			break
		}

		closeRel := strings.IndexByte(rest[open+1:], '}')
		if closeRel < 0 {
			segments = append(segments, SentenceSegment{Text: rest})

			break
		}

		if open > 0 {
			segments = append(segments, SentenceSegment{Text: rest[:open]})
		}

		style := rest[open+1 : open+1+closeRel]
		val := ""
		if argIdx < len(args) {
			val = args[argIdx]
			argIdx++
		}

		segments = append(segments, SentenceSegment{Text: val, Style: style})
		rest = rest[open+1+closeRel+1:]
	}

	return segments
}

// FormatSentence renders a sentence template with positional {...} placeholders into plain text.
func FormatSentence(template string, args ...string) string {
	return JoinSegments(FormatSegments(template, args...))
}

// JoinSegments returns the plain text of a formatted sentence.
func JoinSegments(segments []SentenceSegment) string {
	var buf strings.Builder
	for _, seg := range segments {
		buf.WriteString(seg.Text)
	}

	return buf.String()
}
