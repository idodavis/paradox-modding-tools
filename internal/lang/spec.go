package lang

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
)

const (
	specSpace = " \t\n\r"
)

// SourceKey values describe how a database source row extracts definition keys.
const (
	SourceKeyStmt      = "statement"
	SourceKeyValue     = "value"
	SourceKeyFile      = "file"
	SourceKeyBlockStmt = "block|statement"
	SourceKeyRow       = "row"
	SourceKeyNone      = "none"
)

var specAngleKinds = map[string]ValueKind{
	"unknown": ValueUnknown,
	"any":     ValueAny,
	"number":  ValueNumber,
	"chance":  ValueNumber,
	"weight":  ValueNumber,
	"score":   ValueNumber,
	"date":    ValueDate,
	"string":  ValueString,
	"color":   ValueColor,
}

var validSpecShapes = []Shape{
	ShapeFields, ShapeTriggers, ShapeEffects, ShapeModifiers,
	ShapeSteps, ShapeWeight, ShapeChoice, ShapeWidgets, ShapeAround, ShapeSetup,
}

// SpecField wraps Field so YAML value notation unmarshals directly into a Field.
type SpecField struct {
	Field *Field
}

// UnmarshalText parses facts value notation into s.Field.
func (s *SpecField) UnmarshalText(text []byte) error {
	trimmed := strings.TrimSpace(string(text))
	if trimmed == "" {
		s.Field = nil

		return nil
	}

	parsed, err := ParseSpec(trimmed)
	if err != nil {
		return err
	}

	s.Field = parsed

	return nil
}

// ParseSpec parses a value or block specification in facts notation into a flattened Field.
func ParseSpec(text string) (*Field, error) {
	p := &specParser{text: text}
	field, err := p.parseValue()
	if err != nil {
		return nil, err
	}

	p.skipSpace()
	if p.pos < len(p.text) {
		return nil, fmt.Errorf("unexpected %q in spec", p.text[p.pos:])
	}

	return field, nil
}

type specParser struct {
	text string
	pos  int
}

func (p *specParser) parseValue() (*Field, error) {
	first, singleClosedWord, err := p.parseOne()
	if err != nil {
		return nil, err
	}

	hasOr := false
	for p.consumeOr() {
		hasOr = true
		next, _, err := p.parseOne()
		if err != nil {
			return nil, err
		}

		combineValueOption(first, next)
	}

	if !hasOr && singleClosedWord {
		return nil, fmt.Errorf("invalid spec token %q", first.Enum[0])
	}

	return first, nil
}

func combineValueOption(dst, next *Field) {
	switch {
	case next.ValueKind == ValueBlock:
		combineBlockOption(dst, next)

	case next.ValueKind == ValueString && dst.ValueKind == ValueReference:
		dst.OpenRef = true

	case next.ValueKind == ValueEnum:
		combineEnumOption(dst, next)

	case next.ValueKind == ValueReference && dst.ValueKind == ValueReference &&
		dst.Database != "" && next.Database != "" && dst.Database != next.Database:
		if !slices.Contains(dst.AlsoDatabases, next.Database) {
			dst.AlsoDatabases = append(dst.AlsoDatabases, next.Database)
		}

	case dst.ValueKind == "" || dst.ValueKind == ValueUnknown || dst.ValueKind == ValueBlock:
		dst.ValueKind = next.ValueKind
		dst.Database = cmp.Or(dst.Database, next.Database)
		dst.Scopes = lenSlice(dst.Scopes, next.Scopes)
		dst.OpenRef = dst.OpenRef || next.OpenRef
		dst.Defines = dst.Defines || next.Defines
		dst.MustBeReadFirst = dst.MustBeReadFirst || next.MustBeReadFirst
		dst.TakesScriptValues = dst.TakesScriptValues || next.TakesScriptValues
	}
}

func combineBlockOption(dst, next *Field) {
	dst.Shape = cmp.Or(dst.Shape, next.Shape)
	dst.Scope = cmp.Or(dst.Scope, next.Scope)
	dst.KeysDatabase = cmp.Or(dst.KeysDatabase, next.KeysDatabase)
	dst.ElementDatabase = cmp.Or(dst.ElementDatabase, next.ElementDatabase)
	for key, child := range next.Fields {
		if dst.Fields == nil {
			dst.Fields = make(map[string]*Field)
		}

		if existing := dst.Fields[key]; existing != nil {
			existing.Merge(child)
		} else {
			dst.Fields[key] = child.Clone()
		}
	}

	if dst.ValueKind == "" || dst.ValueKind == ValueUnknown {
		dst.ValueKind = ValueBlock
	}
}

func combineEnumOption(dst, next *Field) {
	for _, word := range next.Enum {
		if !slices.Contains(dst.Enum, word) {
			dst.Enum = append(dst.Enum, word)
		}
	}

	dst.OpenRef = dst.OpenRef || next.OpenRef
	if dst.ValueKind == "" || dst.ValueKind == ValueUnknown || dst.ValueKind == ValueBlock {
		dst.ValueKind = ValueEnum
	}
}

func lenSlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}

	return b
}

func (p *specParser) parseOne() (*Field, bool, error) {
	p.skipSpace()
	if p.pos >= len(p.text) {
		return nil, false, fmt.Errorf("unexpected end of spec")
	}

	switch p.text[p.pos] {
	case '{':
		field, err := p.parseBlock()

		return field, false, err

	case '<':
		inner, err := p.scanAngle()
		if err != nil {
			return nil, false, err
		}

		field, err := parseAngleField(inner)

		return field, false, err

	default:
		return p.parseWordOrEnum()
	}
}

func (p *specParser) parseBlock() (*Field, error) {
	p.pos++
	blk := &Field{ValueKind: ValueBlock}
	for {
		p.skipSpace()
		if p.pos >= len(p.text) {
			return nil, fmt.Errorf("unclosed block in spec")
		}

		if p.text[p.pos] == '}' {
			p.pos++

			return blk, nil
		}

		if err := p.parseBlockItem(blk); err != nil {
			return nil, err
		}
	}
}

func (p *specParser) parseBlockItem(blk *Field) error {
	keyName, angleKey, handled, err := p.scanBlockKey(blk)
	if err != nil || handled {
		return err
	}

	val, err := p.parseValue()
	if err != nil {
		return err
	}

	return applyBlockItem(blk, keyName, angleKey, val)
}

func (p *specParser) scanBlockKey(blk *Field) (string, string, bool, error) {
	if p.text[p.pos] == '<' {
		return p.scanAngleBlockKey(blk)
	}

	saved := p.pos
	word := p.scanWord()
	p.skipSpace()
	if word != "" && !strings.ContainsAny(word, "/<") && p.pos < len(p.text) && p.text[p.pos] == '=' {
		p.pos++

		return word, "", false, nil
	}

	p.pos = saved

	return "", "", false, nil
}

func (p *specParser) scanAngleBlockKey(blk *Field) (string, string, bool, error) {
	saved := p.pos
	inner, err := p.scanAngle()
	if err != nil {
		return "", "", false, err
	}

	p.skipSpace()
	if p.pos < len(p.text) && p.text[p.pos] == '=' {
		p.pos++

		return "", inner, false, nil
	}

	shape, scope, isShape := parseBlockShapeTag(inner)
	if !isShape {
		p.pos = saved

		return "", "", false, nil
	}

	if blk.Shape != "" {
		return "", "", false, fmt.Errorf("duplicate block shape %q", inner)
	}

	blk.Shape, blk.Scope = shape, scope

	return "", "", true, nil
}

func applyBlockItem(blk *Field, keyName, angleKey string, val *Field) error {
	if keyName != "" {
		if blk.Fields == nil {
			blk.Fields = make(map[string]*Field)
		}

		blk.Fields[keyName] = val

		return nil
	}

	if angleKey != "" {
		keyField, err := parseAngleField(angleKey)
		if err != nil {
			return err
		}

		if blk.Fields == nil {
			blk.Fields = make(map[string]*Field)
		}

		switch keyField.ValueKind {
		case ValueNumber:
			val.Weighted = angleKey == "weight"
			blk.Fields[jomini.NumberKey] = val

		case ValueDate:
			blk.Fields[jomini.NumberKey] = val

		case ValueReference:
			blk.KeysDatabase = keyField.Database
			blk.Fields[AnyKey] = val

		default:
			blk.Fields[AnyKey] = val
		}

		return nil
	}

	if blk.ElementDatabase != "" {
		return fmt.Errorf("duplicate element spec in block")
	}

	blk.ElementDatabase = cmp.Or(val.Database, string(val.ValueKind))

	return nil
}

func (p *specParser) scanAngle() (string, error) {
	start := p.pos + 1
	end := strings.IndexByte(p.text[start:], '>')
	if end < 0 {
		return "", fmt.Errorf("unclosed angle bracket in spec")
	}

	inner := p.text[start : start+end]
	p.pos = start + end + 1
	if inner == "" || strings.TrimSpace(inner) != inner {
		return "", fmt.Errorf("invalid angle bracket %q in spec", inner)
	}

	return inner, nil
}

func (p *specParser) parseWordOrEnum() (*Field, bool, error) {
	word := p.scanWord()
	if word == "" {
		return nil, false, fmt.Errorf("unexpected %q in spec", p.text[p.pos:])
	}

	if word == "yes/no" {
		return &Field{ValueKind: ValueBool}, false, nil
	}

	if strings.Contains(word, "/") {
		parts := strings.Split(word, "/")
		var words []string
		open := false
		for i, part := range parts {
			if part == "..." && i == len(parts)-1 && len(words) > 0 {
				open = true

				continue
			}

			if !isSpecIdent(part) {
				return nil, false, fmt.Errorf("invalid enum word %q in spec", part)
			}

			words = append(words, part)
		}

		return &Field{ValueKind: ValueEnum, Enum: words, OpenRef: open}, false, nil
	}

	if word != "or" && isSpecIdent(word) {
		return &Field{ValueKind: ValueEnum, Enum: []string{word}}, true, nil
	}

	return nil, false, fmt.Errorf("invalid spec token %q", word)
}

func (p *specParser) consumeOr() bool {
	saved := p.pos
	p.skipSpace()
	if !strings.HasPrefix(p.text[p.pos:], "or") {
		p.pos = saved

		return false
	}

	after := p.pos + 2
	if after < len(p.text) && strings.IndexByte(specSpace, p.text[after]) < 0 {
		p.pos = saved

		return false
	}

	p.pos = after

	return true
}

func (p *specParser) scanWord() string {
	start := p.pos
	if idx := strings.IndexAny(p.text[p.pos:], specSpace+"{}<>="); idx >= 0 {
		p.pos += idx

		return p.text[start:p.pos]
	}

	p.pos = len(p.text)

	return p.text[start:]
}

func (p *specParser) skipSpace() {
	p.pos += len(p.text[p.pos:]) - len(strings.TrimLeft(p.text[p.pos:], specSpace))
}

func parseAngleField(inner string) (*Field, error) {
	if kind, ok := specAngleKinds[inner]; ok {
		return &Field{
			ValueKind:         kind,
			TakesScriptValues: kind == ValueNumber,
		}, nil
	}

	if rest, ok := strings.CutPrefix(inner, "scope"); ok && (rest == "" || rest[0] == ' ') {
		trimmed := strings.TrimSpace(rest)
		if trimmed == "" {
			return &Field{ValueKind: ValueScope}, nil
		}

		scopes := strings.Split(trimmed, "/")
		for _, sc := range scopes {
			if !isSpecIdent(sc) {
				return nil, fmt.Errorf("invalid scope type %q in spec", sc)
			}
		}

		return &Field{ValueKind: ValueScope, Scopes: scopes}, nil
	}

	tokens := strings.Fields(inner)
	if len(tokens) == 0 {
		return nil, fmt.Errorf("empty reference in spec")
	}

	field := &Field{ValueKind: ValueReference}
	if tokens[0] == "new" {
		field.Defines = true
		tokens = tokens[1:]
	}

	if len(tokens) == 0 {
		return nil, fmt.Errorf("missing database in spec")
	}

	dbName, open := strings.CutSuffix(tokens[0], "?")
	if !isSpecIdent(dbName) {
		return nil, fmt.Errorf("invalid database %q in spec", tokens[0])
	}

	field.Database, field.OpenRef = dbName, open
	for _, mod := range tokens[1:] {
		switch {
		case mod == "first" && !field.MustBeReadFirst:
			field.MustBeReadFirst = true

		case strings.Contains(mod, "%s") && field.Stem == "":
			field.Stem = mod

		default:
			return nil, fmt.Errorf("unexpected modifier %q in reference spec", mod)
		}
	}

	return field, nil
}

func parseBlockShapeTag(inner string) (Shape, string, bool) {
	tokens := strings.Fields(inner)
	if len(tokens) != 1 && (len(tokens) != 3 || tokens[1] != "on") {
		return "", "", false
	}

	shape := Shape(tokens[0])
	if !slices.Contains(validSpecShapes, shape) {
		return "", "", false
	}

	scope := ""
	if len(tokens) == 3 {
		if !isSpecIdent(tokens[2]) {
			return "", "", false
		}

		scope = tokens[2]
	}

	return shape, scope, true
}

func isSpecIdent(word string) bool {
	if word == "" {
		return false
	}

	for _, r := range word {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !valid {
			return false
		}
	}

	return true
}

// StampSource sets src onto f and every descendant Field whose Source is unset or lower-ranked.
func (f *Field) StampSource(src facts.Source) {
	if f == nil || src.Kind == 0 {
		return
	}

	f.Source.SetSource(src)
	for _, child := range f.Fields {
		child.StampSource(src)
	}
}

// Clone returns a deep copy of f.
func (f *Field) Clone() *Field {
	if f == nil {
		return nil
	}

	copied := *f
	copied.AlsoDatabases = slices.Clone(f.AlsoDatabases)
	copied.Scopes = slices.Clone(f.Scopes)
	copied.Enum = slices.Clone(f.Enum)
	copied.After = slices.Clone(f.After)
	if f.Fields != nil {
		copied.Fields = make(map[string]*Field, len(f.Fields))
		for key, child := range f.Fields {
			copied.Fields[key] = child.Clone()
		}
	}

	return &copied
}

// Merge merges other into f so higher-ranked Source facts win while lower-ranked sources fill
// unset attributes and child fields. Description and counts never weaken f.Source.
func (f *Field) Merge(other *Field) {
	if f == nil || other == nil {
		return
	}

	trusted := other.Source.Outranks(f.Source)
	if trusted && other.Source.Kind != 0 {
		f.Source = other.Source
	} else if f.Source.Kind == 0 {
		f.Source = other.Source
	}

	f.mergeValue(other, trusted)
	f.mergeMetadata(other, trusted)
	for key, child := range other.Fields {
		if f.Fields == nil {
			f.Fields = make(map[string]*Field, len(other.Fields))
		}

		if existing := f.Fields[key]; existing != nil {
			existing.Merge(child)
		} else {
			f.Fields[key] = child.Clone()
		}
	}
}

func (f *Field) mergeValue(other *Field, trusted bool) {
	if other.HasValue() && (!f.HasValue() || trusted) {
		f.adoptValueSpec(other, trusted)
	}

	if other.Shape != "" && (f.Shape == "" || trusted) {
		f.Shape = other.Shape
	}

	if other.Scope != "" && (f.Scope == "" || trusted) {
		f.Scope = other.Scope
	}

	if other.KeysDatabase != "" && (f.KeysDatabase == "" || trusted) {
		f.KeysDatabase = other.KeysDatabase
		f.KeysInferred = other.KeysInferred
	}

	if other.ElementDatabase != "" && (f.ElementDatabase == "" || trusted) {
		f.ElementDatabase = other.ElementDatabase
	}
}

func (f *Field) adoptValueSpec(other *Field, trusted bool) {
	if other.ValueKind != ValueBlock || !f.HasValue() {
		f.ValueKind = other.ValueKind
	}

	if other.Database != "" && (f.Database == "" || trusted) {
		f.Database = other.Database
	}

	if len(other.AlsoDatabases) > 0 && (len(f.AlsoDatabases) == 0 || trusted) {
		f.AlsoDatabases = slices.Clone(other.AlsoDatabases)
	}

	if len(other.Scopes) > 0 && (len(f.Scopes) == 0 || trusted) {
		f.Scopes = slices.Clone(other.Scopes)
	}

	if len(other.Enum) > 0 && (len(f.Enum) == 0 || trusted) {
		f.Enum = slices.Clone(other.Enum)
	}

	f.OpenRef = selectBool(f.OpenRef, other.OpenRef, trusted)
	f.Defines = selectBool(f.Defines, other.Defines, trusted)
	f.MustBeReadFirst = selectBool(f.MustBeReadFirst, other.MustBeReadFirst, trusted)
	f.TakesScriptValues = f.TakesScriptValues || other.TakesScriptValues
	f.Nested = f.Nested || other.Nested
	if other.Stem != "" && (f.Stem == "" || trusted) {
		f.Stem = other.Stem
	}
}

func (f *Field) mergeMetadata(other *Field, trusted bool) {
	if other.Required != "" && (f.Required == "" || trusted) {
		f.Required = other.Required
	}

	if other.Default != "" && (f.Default == "" || trusted) {
		f.Default = other.Default
	}

	if other.Description != "" && (f.Description == "" || trusted) {
		f.Description = other.Description
	}

	if len(other.After) > 0 && (len(f.After) == 0 || trusted) {
		f.After = slices.Clone(other.After)
	}

	f.Weighted = f.Weighted || other.Weighted
	f.Plain = f.Plain || other.Plain
	f.IsKey = f.IsKey || other.IsKey
	f.IsSubgroup = f.IsSubgroup || other.IsSubgroup
	f.IsPriority = f.IsPriority || other.IsPriority
	f.IsStartScope = f.IsStartScope || other.IsStartScope
	f.SeenCount += other.SeenCount
	f.BlockCount += other.BlockCount
}

func selectBool(cur, incoming, trusted bool) bool {
	if trusted {
		return incoming || cur
	}

	return cur || incoming
}

// ProseRow is one prose sentence entry attached to a facts key or symbol row.
type ProseRow struct {
	Kind string `yaml:"kind"`
	Text string `yaml:"text"`
}

// DocFileTypeRow is one row of doc_types in facts YAML. Its Field has no Source: the doc or dump
// that writes the type is the source.
type DocFileTypeRow struct {
	Name  string    `yaml:"name"`
	Value SpecField `yaml:"value"`
}

// KeyRow is one row of keys in facts YAML.
type KeyRow struct {
	Name     string       `yaml:"name"`
	Value    SpecField    `yaml:"value"`
	Required bool         `yaml:"required"`
	Default  string       `yaml:"default"`
	After    []string     `yaml:"after"`
	Prose    []ProseRow   `yaml:"prose"`
	Source   facts.Source `yaml:"-"`
}

// SetSource attaches src to r and its parsed Field.
func (r *KeyRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
	if r.Value.Field != nil {
		r.Value.Field.StampSource(src)
	}
}

// ToField converts r into a Field ready for merging into its database.
func (r KeyRow) ToField() *Field {
	field := &Field{Source: r.Source, Default: r.Default, After: slices.Clone(r.After)}
	if r.Value.Field != nil {
		field = r.Value.Field.Clone()
		field.StampSource(r.Source)
		field.Default = cmp.Or(r.Default, field.Default)
		if len(r.After) > 0 {
			field.After = slices.Clone(r.After)
		}
	}

	if r.Required {
		field.Required = RequirementAlways
	}

	for _, p := range r.Prose {
		if p.Text != "" {
			field.Description = strings.TrimSpace(field.Description + " " + p.Text)
		}
	}

	return field
}

// DatabaseSource describes where one database's definitions live in files and how keys are read.
type DatabaseSource struct {
	Files  []string `yaml:"files"`
	Inside string   `yaml:"inside"`
	Not    []string `yaml:"not"`
	Only   string   `yaml:"only"` // a glob every key fits
	Before string   `yaml:"before"`
	Key    string   `yaml:"key"`
	Sets   []string `yaml:"sets"`
	Picked string   `yaml:"picked"`
	Local  bool     `yaml:"local"`
}

// RoleFields names fields within a definition block that carry structural or display roles.
type RoleFields struct {
	Subgroup    string            `yaml:"subgroup"`
	Parent      string            `yaml:"parent"`
	Scope       string            `yaml:"scope"`
	Scopes      map[string]string `yaml:"scopes"`
	Namespace   string            `yaml:"namespace"`
	Title       []string          `yaml:"title"`
	Description []string          `yaml:"description"`
	Icon        []string          `yaml:"icon"`
	IconPath    string            `yaml:"icon_path"`
}

// OverlayRule is the override sub-mapping on a database facts row.
type OverlayRule struct {
	Keep     Policy   `yaml:"keep"`
	Priority string   `yaml:"priority"`
	Joined   []string `yaml:"joined"`
	Once     []string `yaml:"once"`
	Above    []string `yaml:"above"`
	AnyCase  bool     `yaml:"any_case"`
}

// DatabaseRule is one row of databases in facts YAML.
type DatabaseRule struct {
	Name        string           `yaml:"name"`
	Kind        string           `yaml:"kind"`
	Sources     []DatabaseSource `yaml:"sources"`
	Override    OverlayRule      `yaml:"override"`
	Modes       string           `yaml:"modes"`
	Roles       RoleFields       `yaml:"roles"`
	Aliases     []string         `yaml:"aliases"`
	Mirrors     bool             `yaml:"mirrors"`     // its keys repeat those of other databases
	Placeholder string           `yaml:"placeholder"` // the game's word for one of its definitions
	Dynamic     bool             `yaml:"dynamic"`
	TextOnly    bool             `yaml:"text_only"`
	Dump        string           `yaml:"dump"`
	Source      facts.Source     `yaml:"-"`
}

// SetSource attaches src to r.
func (r *DatabaseRule) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// OverlayDefaults decodes the overlay section of facts YAML.
type OverlayDefaults struct {
	Keep        Policy       `yaml:"keep"`
	ModesFolder string       `yaml:"modes_folder"`
	ModesKeep   Policy       `yaml:"modes_keep"`
	Source      facts.Source `yaml:"-"`
}

// SetSource attaches src to d.
func (d *OverlayDefaults) SetSource(src facts.Source) {
	d.Source.SetSource(src)
}

// FunctionRow is one row of functions in facts YAML.
type FunctionRow struct {
	Name   string       `yaml:"name"`
	Kind   string       `yaml:"kind"`
	Args   []SpecField  `yaml:"args"`
	Source facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *FunctionRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// KeyPattern is one row of patterns in facts YAML.
type KeyPattern struct {
	Name        string       `yaml:"name"`
	Title       []string     `yaml:"title"`
	Description []string     `yaml:"description"`
	Source      facts.Source `yaml:"-"`
}

// SetSource attaches src to p.
func (p *KeyPattern) SetSource(src facts.Source) {
	p.Source.SetSource(src)
}

// EmptyValueRow is one row of nulls in facts YAML, naming a placeholder word such as "none".
type EmptyValueRow struct {
	Value  string       `yaml:"value"`
	Source facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *EmptyValueRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// MadeSymbolRule describes how a facts symbol template makes symbols from a database's keys.
type MadeSymbolRule struct {
	FromDatabase string `yaml:"from_db"`
	Prototype    string `yaml:"prototype"`
}

// SymbolRow is one row of symbols in facts YAML.
type SymbolRow struct {
	Name         string         `yaml:"name"`
	Kind         SymbolKind     `yaml:"kind"`
	Shapes       []Shape        `yaml:"shapes"`
	After        []string       `yaml:"after"`
	Phrase       string         `yaml:"phrase"`
	Negates      bool           `yaml:"negates"`
	Preview      bool           `yaml:"preview"`
	Temporary    bool           `yaml:"temporary"`
	Global       bool           `yaml:"global"`
	Plain        bool           `yaml:"plain"`
	Value        SpecField      `yaml:"value"`
	Colon        SpecField      `yaml:"colon"`
	InputScopes  []string       `yaml:"input_scopes"`
	OutputScopes []string       `yaml:"output_scopes"`
	Prose        []ProseRow     `yaml:"prose"`
	Generated    MadeSymbolRule `yaml:"generated"`
	Source       facts.Source   `yaml:"-"`
}

// SetSource attaches src to r and its parsed value/colon fields.
func (r *SymbolRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
	if r.Value.Field != nil {
		r.Value.Field.StampSource(src)
	}

	if r.Colon.Field != nil {
		r.Colon.Field.StampSource(src)
	}
}

// PictureRow is one row of pictures in facts YAML.
type PictureRow struct {
	Database   string       `yaml:"database"`
	Key        string       `yaml:"key"`
	Folder     string       `yaml:"folder"`
	Field      string       `yaml:"field"`
	Template   string       `yaml:"pattern"`
	Painting   bool         `yaml:"painting"`
	Silhouette bool         `yaml:"silhouette"`
	Source     facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *PictureRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// Kind returns PicturePainting for painting rows and PictureIcon otherwise.
func (r PictureRow) Kind() PictureKind {
	if r.Painting {
		return PicturePainting
	}

	return PictureIcon
}

// Holds reports whether r applies to database (empty r.Database holds for every database).
func (r PictureRow) Holds(database string) bool {
	return r.Database == "" || r.Database == database
}

// IconDatabaseRow maps an _ICON_PATH define key to the database whose icons live in its folder.
type IconDatabaseRow struct {
	Define   string       `yaml:"define"`
	Database string       `yaml:"database"`
	Source   facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *IconDatabaseRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// FiringFieldRow names a key path within a database whose references fire events, on_actions or
// decisions.
type FiringFieldRow struct {
	Database string       `yaml:"database"`
	KeyPath  string       `yaml:"key_path"`
	Source   facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *FiringFieldRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// RelationRow describes one non-firing relation between two databases for Almanac and icons.
type RelationRow struct {
	Relation  string       `yaml:"relation"`
	Database  string       `yaml:"database"`
	Target    string       `yaml:"target"`
	KeyPath   string       `yaml:"key_path"`
	Pattern   string       `yaml:"pattern"`
	AmountKey string       `yaml:"amount_key"`
	Nested    bool         `yaml:"nested"`
	Named     bool         `yaml:"named"`
	Backward  bool         `yaml:"backward"`
	Share     bool         `yaml:"share"`
	Counted   bool         `yaml:"counted"`
	Source    facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *RelationRow) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// RankDatabases returns every database whose Source.Files match target, ordered with top-level
// matches first (returned count), then highest path specificity, non-field keys and name.
func RankDatabases(all map[string]*Database, target string, isFolder bool) ([]string, int) {
	clean := cleanRelPath(target)
	if clean == "" || len(all) == 0 {
		return nil, 0
	}

	type pathMatch struct {
		dbKey string
		top   bool
		score int
	}

	var matches []pathMatch
	topCount := 0
	for dbKey, d := range all {
		bestTop, bestScore := false, -1
		for _, src := range d.Rule.Sources {
			if src.Before != "" {
				continue
			}

			rank := MatchSourcePaths(src.Files, clean, isFolder)
			if rank < 0 {
				continue
			}

			top := src.Inside == "" || src.Inside == "**"
			score := rank * 2
			if !IsFieldSourceKey(src.Key) {
				score++
			}

			if bestScore < 0 || (top && !bestTop) || (top == bestTop && score > bestScore) {
				bestTop, bestScore = top, score
			}
		}

		if bestScore >= 0 {
			if bestTop {
				topCount++
			}

			matches = append(matches, pathMatch{dbKey: dbKey, top: bestTop, score: bestScore})
		}
	}

	slices.SortFunc(matches, func(a, b pathMatch) int {
		if a.top != b.top {
			if a.top {
				return -1
			}

			return 1
		}

		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.dbKey, b.dbKey))
	})

	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.dbKey
	}

	return out, topCount
}

// MatchSourcePaths ranks source path patterns against target from -1 (no match) upward.
func MatchSourcePaths(paths []string, target string, isFolder bool) int {
	const (
		rankDirect = 1000
		rankExact  = 2000
	)

	folder, best := path.Dir(target), -1
	for _, raw := range paths {
		clean, rank := cleanRelPath(raw), -1
		switch {
		case clean == "":
		case clean == target:
			rank = rankExact
		case isFolder && path.Dir(clean) == target && strings.Contains(path.Base(clean), "."):
			rank = rankDirect
		case strings.Contains(clean, "**"):
			rank = matchDoubleStar(clean, target, isFolder)
		case !isFolder && strings.Contains(clean, "*"):
			if ok, _ := path.Match(clean, target); ok {
				rank = rankDirect
			}
		case !isFolder && folder == clean:
			rank = rankDirect
		}

		best = max(best, rank)
	}

	return best
}

func matchDoubleStar(clean, target string, isFolder bool) int {
	prefix, rest, _ := strings.Cut(clean, "**")
	prefix, suffix := strings.TrimSuffix(prefix, "/"), strings.TrimPrefix(rest, "/")
	if prefix != "" && !isUnderFolder(target, prefix) {
		return -1
	}

	ok := suffix == ""
	if !ok && !isFolder && strings.HasPrefix(suffix, "*.") {
		ok = strings.EqualFold(path.Ext(target), suffix[1:])
	} else if !ok && !isFolder {
		ok, _ = path.Match(strings.ToLower(suffix), strings.ToLower(path.Base(target)))
	}

	if !ok {
		return -1
	}

	rank := 1
	if prefix != "" {
		rank += (strings.Count(prefix, "/") + 1) * 2
	}

	if suffix != "" {
		rank++
	}

	return rank
}

func cleanRelPath(raw string) string {
	trimmed := strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/")
	if trimmed == "" || trimmed == "." {
		return ""
	}

	return path.Clean(trimmed)
}

func isUnderFolder(target, folder string) bool {
	return target == folder || strings.HasPrefix(target, folder+"/")
}

// IsFieldSourceKey reports whether a DatabaseSource.Key names a child statement field rather than
// a structural extraction mode.
func IsFieldSourceKey(key string) bool {
	switch key {
	case "", SourceKeyStmt, SourceKeyValue, SourceKeyFile, SourceKeyBlockStmt, SourceKeyRow, SourceKeyNone:
		return false
	}

	return true
}

// CloneStrings clones all kept strings inside s so no substring pins raw vanilla file buffers in
// memory after schema construction.
func (s *Schema) CloneStrings() {
	for name, d := range s.Databases {
		delete(s.Databases, name)
		clonedName := strings.Clone(name)
		d.Name = clonedName
		d.Readme = strings.Clone(d.Readme)
		cloneFieldStrings(d.Field)
		for key, sym := range d.Symbols {
			delete(d.Symbols, key)
			cloneSymbolStrings(sym)
			d.Symbols[strings.Clone(key)] = sym
		}

		for i, k := range d.Keys {
			d.Keys[i] = strings.Clone(k)
		}

		for _, sym := range d.StarKeys {
			cloneSymbolStrings(sym)
		}

		s.Databases[clonedName] = d
	}

	for key, copies := range s.ScriptedCopies {
		delete(s.ScriptedCopies, key)
		for i := range copies {
			copies[i].Copy.Database = strings.Clone(copies[i].Copy.Database)
			copies[i].Copy.Name = strings.Clone(copies[i].Copy.Name)
			copies[i].Copy.Mode = strings.Clone(copies[i].Copy.Mode)
			copies[i].FoldedPath = strings.Clone(copies[i].FoldedPath)
			copies[i].RelativePath = strings.Clone(copies[i].RelativePath)
			cloneSymbolStrings(copies[i].Symbol)
		}

		s.ScriptedCopies[strings.Clone(key)] = copies
	}

	clonedUnlisted := make(map[string]bool, len(s.UnlistedCalls))
	for callKey := range s.UnlistedCalls {
		clonedUnlisted[strings.Clone(callKey)] = true
	}

	s.UnlistedCalls = clonedUnlisted
}

func cloneSymbolStrings(sym *Symbol) {
	if sym == nil {
		return
	}

	sym.Database = strings.Clone(sym.Database)
	sym.Key = strings.Clone(sym.Key)
	sym.Description = strings.Clone(sym.Description)
	sym.Example = strings.Clone(sym.Example)
	sym.Target = strings.Clone(sym.Target)
	sym.Path = strings.Clone(sym.Path)
	sym.ArgumentKey = strings.Clone(sym.ArgumentKey)
	for i, sc := range sym.Scopes {
		sym.Scopes[i] = strings.Clone(sc)
	}

	if len(sym.Saves) > 0 {
		cloned := make(map[string]string, len(sym.Saves))
		for k, v := range sym.Saves {
			cloned[strings.Clone(k)] = strings.Clone(v)
		}

		sym.Saves = cloned
	}

	cloneFieldStrings(sym.Field)
	cloneFieldStrings(sym.Union)
}

func cloneFieldStrings(f *Field) {
	if f == nil {
		return
	}

	f.Database = strings.Clone(f.Database)
	f.KeysDatabase = strings.Clone(f.KeysDatabase)
	f.ElementDatabase = strings.Clone(f.ElementDatabase)
	f.Default = strings.Clone(f.Default)
	f.Description = strings.Clone(f.Description)
	f.Scope = strings.Clone(f.Scope)
	f.Stem = strings.Clone(f.Stem)
	for i, db := range f.AlsoDatabases {
		f.AlsoDatabases[i] = strings.Clone(db)
	}

	for i, sc := range f.Scopes {
		f.Scopes[i] = strings.Clone(sc)
	}

	for i, word := range f.Enum {
		f.Enum[i] = strings.Clone(word)
	}

	if len(f.Fields) > 0 {
		cloned := make(map[string]*Field, len(f.Fields))
		for k, child := range f.Fields {
			cloneFieldStrings(child)
			cloned[strings.Clone(k)] = child
		}

		f.Fields = cloned
	}
}
