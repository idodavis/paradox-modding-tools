// Package facts reads PMT's hand-written game facts and app tables from embedded YAML files into
// caller-supplied Go types.
//
// Each facts row carries its source confidence in "by" (doc, dump, log, wiki, or seen) and an
// optional "doubt" phrase, attached as a Source on any row implementing SetSource(Source).
//
// # Robustness
//
// Unknown game identifiers return an error on Rows and App, and 0 on Hash. Missing sections return
// nil with no error. Malformed YAML, unknown fields, duplicate keys, empty "names" lists, or
// empty or invalid "by" values return errors naming the file and line number.
package facts

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v4"
)

const (
	sharedFile = "shared.yaml"
	appFile    = "pmt.yaml"
	yamlExt    = ".yaml"
)

//go:embed *.yaml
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

// Source records where a language fact came from, how sure it is, and any doubt note.
type Source struct {
	Kind      SourceKind
	Certainty Certainty
	Doubt     string
}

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

// Sourced is implemented by decoded row structs that record their YAML Source.
type Sourced interface {
	SetSource(Source)
}

var sourceBy = map[string]Source{
	"doc":  {Kind: SourceFacts, Certainty: CertaintyCertain},
	"dump": {Kind: SourceFacts, Certainty: CertaintyCertain},
	"log":  {Kind: SourceFacts, Certainty: CertaintyCertain},
	"seen": {Kind: SourceFacts, Certainty: CertaintyPossible, Doubt: "counted in vanilla"},
	"wiki": {Kind: SourceFacts, Certainty: CertaintyLikely, Doubt: "a wiki says it"},
}

type rowKind uint8

const (
	rowFacts rowKind = iota + 1
	rowApp
)

type parsedFile struct {
	sections map[string]*yaml.Node
	err      error
}

type sectionBlock struct {
	By    *string     `yaml:"by"`
	Doubt string      `yaml:"doubt"`
	Rows  []yaml.Node `yaml:"rows"`
}

type rowHeader struct {
	Name      string   `yaml:"name"`
	Names     []string `yaml:"names"`
	Kind      string   `yaml:"kind"`
	Colon     string   `yaml:"colon"`
	OwnerType string   `yaml:"owner_type"`
}

type rowKey struct {
	key, kind, ownerType string
	hasColon             bool
}

type sourcedRow[T any] struct {
	Row   T        `yaml:",inline"`
	By    *string  `yaml:"by"`
	Doubt string   `yaml:"doubt"`
	Names []string `yaml:"names"`
}

type sectionReader struct {
	file     string
	section  string
	defBy    string
	defDoubt string
	kind     rowKind
}

func (r sectionReader) expandKeys(node *yaml.Node, header *rowHeader) ([]string, bool, error) {
	if !hasMappingKey(node, "names") {
		return []string{header.Name}, false, nil
	}

	if header.Name != "" {
		return nil, false, fmt.Errorf("%s:%d: row cannot set both \"name\" and \"names\"", r.file, node.Line)
	}

	if len(header.Names) == 0 || slices.Contains(header.Names, "") {
		return nil, false, fmt.Errorf("%s:%d: \"names\" must be a non-empty list of keys", r.file, node.Line)
	}

	return header.Names, true, nil
}

func (r sectionReader) source(line int, rawBy *string, doubt string) (Source, error) {
	doubt = strings.TrimSpace(doubt)
	by := r.defBy
	if rawBy != nil {
		by = strings.TrimSpace(*rawBy)
		if by == "" {
			return Source{}, fmt.Errorf("%s:%d: empty \"by\"", r.file, line)
		}
	} else if doubt == "" {
		doubt = r.defDoubt
	}

	if by == "" {
		return Source{}, fmt.Errorf("%s:%d: missing \"by\"", r.file, line)
	}

	src, ok := sourceBy[by]
	if !ok {
		return Source{}, fmt.Errorf("%s:%d: unknown \"by\" %q", r.file, line, by)
	}

	if doubt != "" {
		src.Doubt = doubt
	}

	return src, nil
}

// store caches parsed YAML section trees for one fs.FS so each file is parsed once.
type store struct {
	fsys  fs.FS
	mu    sync.Mutex
	files map[string]*parsedFile
}

func newStore(fsys fs.FS) *store {
	return &store{fsys: fsys, files: make(map[string]*parsedFile)}
}

// Games returns the identifiers of all games with an embedded facts file, sorted.
func Games() []string {
	return embeddedStore.games()
}

// Rows returns the rows of section for game, merging shared.yaml with the game's file. It returns
// nil with no error when neither file holds section.
func Rows[T any](game, section string) ([]T, error) {
	return rows[T](embeddedStore, game, section)
}

// App returns PMT's own rows of section, which carry no source confidence. When game is empty it
// reads pmt.yaml alone; otherwise it merges pmt.yaml, shared.yaml, and the game's file.
func App[T any](game, section string) ([]T, error) {
	return app[T](embeddedStore, game, section)
}

// Hash returns a stable content hash of shared.yaml and the game's file, excluding pmt.yaml. It
// returns 0 when game has no file.
func Hash(game string) uint64 {
	return embeddedStore.hash(game)
}

func (s *store) games() []string {
	entries, err := fs.ReadDir(s.fsys, ".")
	if err != nil {
		return nil
	}

	var list []string
	for _, entry := range entries {
		file := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(file, yamlExt) && file != sharedFile && file != appFile {
			list = append(list, strings.TrimSuffix(file, yamlExt))
		}
	}

	slices.Sort(list)

	return list
}

func (s *store) hasGame(game string) bool {
	if game == "" || game == "shared" || game == "pmt" || strings.ContainsAny(game, "/\\") {
		return false
	}

	_, err := fs.Stat(s.fsys, game+yamlExt)

	return err == nil
}

func (s *store) hash(game string) uint64 {
	if !s.hasGame(game) {
		return 0
	}

	gameRaw, err := fs.ReadFile(s.fsys, game+yamlExt)
	if err != nil {
		return 0
	}

	// shared.yaml may be absent in tests; missing bytes hash as empty.
	sharedRaw, _ := fs.ReadFile(s.fsys, sharedFile)
	sum := sha256.New()
	sum.Write(normalizeNewlines(sharedRaw))
	sum.Write([]byte{0})
	sum.Write(normalizeNewlines(gameRaw))

	return binary.BigEndian.Uint64(sum.Sum(nil)[:8])
}

func (s *store) section(file, section string) ([]*yaml.Node, bool, string, string, error) {
	s.mu.Lock()
	parsed := s.files[file]
	if parsed == nil {
		parsed = parseFile(s.fsys, file)
		s.files[file] = parsed
	}
	s.mu.Unlock()

	if parsed.err != nil {
		if errors.Is(parsed.err, fs.ErrNotExist) && file == sharedFile {
			return nil, false, "", "", nil
		}

		return nil, false, "", "", parsed.err
	}

	val := parsed.sections[section]
	if val == nil || val.ShortTag() == "!!null" {
		return nil, false, "", "", nil
	}

	switch val.Kind {
	case yaml.SequenceNode:
		return val.Content, false, "", "", nil

	case yaml.MappingNode:
		return decodeMappingSection(file, val)

	default:
		return nil, false, "", "", fmt.Errorf("%s:%d: section %q must be a list or mapping", file, val.Line, section)
	}
}

func decodeMappingSection(file string, val *yaml.Node) ([]*yaml.Node, bool, string, string, error) {
	if !hasMappingKey(val, "rows") {
		return []*yaml.Node{val}, true, "", "", nil
	}

	var sec sectionBlock
	if err := val.Load(&sec, yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
		return nil, false, "", "", fmt.Errorf("%s:%d: %w", file, val.Line, err)
	}

	defBy := ""
	if sec.By != nil {
		defBy = strings.TrimSpace(*sec.By)
		if defBy == "" {
			return nil, false, "", "", fmt.Errorf("%s:%d: empty \"by\"", file, val.Line)
		}
	}

	nodes := make([]*yaml.Node, len(sec.Rows))
	for i := range sec.Rows {
		nodes[i] = &sec.Rows[i]
	}

	return nodes, false, defBy, strings.TrimSpace(sec.Doubt), nil
}

func rows[T any](s *store, game, section string) ([]T, error) {
	if !s.hasGame(game) {
		return nil, fmt.Errorf("unknown game %q", game)
	}

	return decodeRows[T](s, []string{sharedFile, game + yamlExt}, section, rowFacts)
}

func app[T any](s *store, game, section string) ([]T, error) {
	files := []string{appFile}
	if game != "" {
		if !s.hasGame(game) {
			return nil, fmt.Errorf("unknown game %q", game)
		}

		files = append(files, sharedFile, game+yamlExt)
	}

	return decodeRows[T](s, files, section, rowApp)
}

type rowList[T any] struct {
	out       []T
	sources   []Source
	byKey     map[rowKey]int
	singleRow bool
}

func (l *rowList[T]) slot(rk rowKey, single bool) int {
	if single && l.singleRow && len(l.out) == 1 {
		return 0
	}

	if rk.key != "" {
		if existing, exists := l.byKey[rk]; exists {
			l.singleRow = single && l.singleRow

			return existing
		}

		l.byKey[rk] = len(l.out)
	}

	pos := len(l.out)
	var zero T
	l.out = append(l.out, zero)
	l.sources = append(l.sources, Source{})
	l.singleRow = single && len(l.out) == 1

	return pos
}

func decodeRows[T any](s *store, files []string, section string, kind rowKind) ([]T, error) {
	rows := rowList[T]{byKey: make(map[rowKey]int)}
	for _, file := range files {
		nodes, single, defBy, defDoubt, err := s.section(file, section)
		if err != nil {
			return nil, err
		}

		reader := sectionReader{
			file:     file,
			section:  section,
			defBy:    defBy,
			defDoubt: defDoubt,
			kind:     kind,
		}
		if err := decodeFileNodes(&rows, reader, nodes, single); err != nil {
			return nil, err
		}
	}

	for i := range rows.out {
		if rows.sources[i].Kind != 0 {
			if target, ok := any(&rows.out[i]).(Sourced); ok {
				target.SetSource(rows.sources[i])
			}
		}
	}

	return rows.out, nil
}

func decodeFileNodes[T any](
	rows *rowList[T], reader sectionReader, nodes []*yaml.Node, single bool,
) error {
	for _, rawNode := range nodes {
		if rawNode.Kind != yaml.MappingNode {
			return fmt.Errorf("%s:%d: row must be a mapping", reader.file, rawNode.Line)
		}

		var header rowHeader
		if err := rawNode.Load(&header); err != nil {
			return fmt.Errorf("%s:%d: %w", reader.file, rawNode.Line, err)
		}

		expanded, hasNames, err := reader.expandKeys(rawNode, &header)
		if err != nil {
			return err
		}

		for _, key := range expanded {
			rowKindKey := header.Kind
			if reader.section == "databases" {
				rowKindKey = ""
			}

			rk := rowKey{key: key, kind: rowKindKey, ownerType: header.OwnerType, hasColon: header.Colon != ""}
			pos := rows.slot(rk, single)
			overrideKey := ""
			if hasNames {
				overrideKey = key
			}

			src, err := decodeInto(reader, &rows.out[pos], rawNode, overrideKey)
			if err != nil {
				return err
			}

			rows.sources[pos] = src
		}
	}

	return nil
}

func decodeInto[T any](
	r sectionReader, dst *T, node *yaml.Node, overrideKey string,
) (Source, error) {
	var src Source
	if r.kind == rowFacts {
		wrapped := sourcedRow[T]{Row: *dst}
		if err := node.Load(&wrapped, yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
			return Source{}, fmt.Errorf("%s:%d: %w", r.file, node.Line, err)
		}

		var err error
		src, err = r.source(node.Line, wrapped.By, wrapped.Doubt)
		if err != nil {
			return Source{}, err
		}

		*dst = wrapped.Row
	} else if err := node.Load(dst, yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
		return Source{}, fmt.Errorf("%s:%d: %w", r.file, node.Line, err)
	}

	if overrideKey != "" {
		keyMap := &yaml.Node{
			Kind: yaml.MappingNode,
			Line: node.Line,
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "name", Line: node.Line},
				{Kind: yaml.ScalarNode, Value: overrideKey, Line: node.Line},
			},
		}
		if err := keyMap.Load(dst, yaml.WithKnownFields()); err != nil {
			return Source{}, fmt.Errorf("%s:%d: %w", r.file, node.Line, err)
		}
	}

	return src, nil
}

func hasMappingKey(node *yaml.Node, key string) bool {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return true
		}
	}

	return false
}

func normalizeNewlines(raw []byte) []byte {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	return []byte(text)
}

func parseFile(fsys fs.FS, file string) *parsedFile {
	raw, err := fs.ReadFile(fsys, file)
	if err != nil {
		return &parsedFile{err: err}
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(normalizeNewlines(raw), &doc); err != nil {
		return &parsedFile{err: fmt.Errorf("%s: %w", file, err)}
	}

	if len(doc.Content) == 0 || doc.Content[0].ShortTag() == "!!null" {
		return &parsedFile{}
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return &parsedFile{err: fmt.Errorf("%s:%d: top level must be a mapping", file, root.Line)}
	}

	sections := make(map[string]*yaml.Node, len(root.Content)/2)
	for i := 0; i+1 < len(root.Content); i += 2 {
		keyNode := root.Content[i]
		if _, dup := sections[keyNode.Value]; dup {
			return &parsedFile{err: fmt.Errorf("%s:%d: duplicate key %q", file, keyNode.Line, keyNode.Value)}
		}

		sections[keyNode.Value] = root.Content[i+1]
	}

	return &parsedFile{sections: sections}
}

// CheckFix describes the quick fix offered for a Check.
type CheckFix struct {
	Label   string `json:"label,omitempty" yaml:"label"`
	IsGuess bool   `json:"isGuess,omitempty" yaml:"is_guess"`
}

// Check is one row of the table of checks in pmt.yaml.
type Check struct {
	Code               string            `json:"code" yaml:"code"`
	Title              string            `json:"title" yaml:"title"`
	Description        string            `json:"description" yaml:"description"`
	Severity           Severity          `json:"severity" yaml:"severity"`
	DependencySeverity Severity          `json:"dependencySeverity,omitempty" yaml:"dependency_severity"`
	Topic              string            `json:"topic" yaml:"topic"`
	Question           string            `json:"question" yaml:"question"`
	HealthOnly         bool              `json:"healthOnly" yaml:"health_only"`
	Sentence           string            `json:"sentence" yaml:"sentence"`
	ElsewhereSentence  string            `json:"elsewhereSentence,omitempty" yaml:"elsewhere_sentence"`
	MergedSentence     string            `json:"mergedSentence,omitempty" yaml:"merged_sentence"`
	Doubt              string            `json:"doubt,omitempty" yaml:"doubt"`
	Advice             string            `json:"advice" yaml:"advice"`
	ParseErrors        map[string]string `json:"-" yaml:"parse_errors"`
	Fix                CheckFix          `json:"fix,omitempty" yaml:"fix"`
}

// SeverityRow describes how one diagnostic severity is presented on screen.
type SeverityRow struct {
	Key      Severity `json:"key" yaml:"key"`
	Label    string   `json:"label" yaml:"label"`
	Icon     string   `json:"icon" yaml:"icon"`
	Color    string   `json:"color" yaml:"color"`
	Noun     string   `json:"noun" yaml:"noun"`
	Nouns    string   `json:"nouns" yaml:"nouns"`
	Counts   bool     `json:"counts" yaml:"counts"`
	Fix      bool     `json:"fix" yaml:"fix"`
	Sentence string   `json:"sentence" yaml:"sentence"`
}

// Topic is one topic grouping of checks in pmt.yaml.
type Topic struct {
	Key   string `json:"key" yaml:"key"`
	Label string `json:"label" yaml:"label"`
}

// WinnerReason describes why the game keeps one copy of a key over another.
type WinnerReason struct {
	Key      string `json:"key" yaml:"key"`
	Label    string `json:"label" yaml:"label"`
	Sentence string `json:"sentence" yaml:"sentence"`
}

// SentenceSegment is one piece of a formatted sentence: plain text, or a value styled by its tag.
type SentenceSegment struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

// The tables a diagnostic is made from are decoded once, since a scan makes millions.
var (
	checks = sync.OnceValue(func() []Check {
		rows := readTable[Check]("checks")
		for i := range rows {
			rows[i].Question = cmp.Or(rows[i].Question, "health")
		}

		return rows
	})
	severities    = sync.OnceValue(func() []SeverityRow { return readTable[SeverityRow]("severities") })
	winnerReasons = sync.OnceValue(func() []WinnerReason { return readTable[WinnerReason]("winner_reasons") })
)

func readTable[T any](section string) []T {
	// TestApp_EmbeddedTables fails on a table that does not decode.
	rows, _ := App[T]("", section)

	return rows
}

// ListChecks returns every check row from pmt.yaml in table order, for reading only.
func ListChecks() []Check {
	return checks()
}

// LookupCheck returns the check with the given code, or false if none exists.
func LookupCheck(code string) (Check, bool) {
	for _, row := range checks() {
		if row.Code == code {
			return row, true
		}
	}

	return Check{}, false
}

// ListSeverities returns the diagnostic severities from pmt.yaml, worst first, for reading only.
func ListSeverities() []SeverityRow {
	return severities()
}

// LookupSeverity returns the SeverityRow for key, or false if unknown.
func LookupSeverity(key Severity) (SeverityRow, bool) {
	for _, row := range severities() {
		if row.Key == key {
			return row, true
		}
	}

	return SeverityRow{}, false
}

// ListTopics returns the check topic rows from pmt.yaml.
func ListTopics() []Topic {
	return readTable[Topic]("topics")
}

// ListWinnerReasons returns the winner reason rows from pmt.yaml, for reading only.
func ListWinnerReasons() []WinnerReason {
	return winnerReasons()
}

// LookupWinnerReason returns the winner reason for key, or false if none exists.
func LookupWinnerReason(key string) (WinnerReason, bool) {
	for _, row := range winnerReasons() {
		if row.Key == key {
			return row, true
		}
	}

	return WinnerReason{}, false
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

// FormatSegments splits a sentence template with positional {...} placeholders into styled segments.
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

		if val != "" {
			segments = append(segments, SentenceSegment{Text: val, Style: style})
		}

		rest = rest[open+1+closeRel+1:]
	}

	return segments
}

// FormatSentence fills a sentence template's positional {...} placeholders as plain text.
func FormatSentence(template string, args ...string) string {
	var buf strings.Builder
	for _, seg := range FormatSegments(template, args...) {
		buf.WriteString(seg.Text)
	}

	return buf.String()
}
