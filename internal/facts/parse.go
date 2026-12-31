package facts

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// TermKind classifies one alternative inside an accepts or field Type expression.
type TermKind uint8

// TermKind constants.
const (
	TermScalar TermKind = iota + 1
	TermBlock
	TermRef
	TermNewRef
	TermEarlierRef
	TermList
	TermScope
	TermFilePath
	TermLiteral
	TermNamed
	TermAny
)

// Term is one alternative in an accepts or field type expression.
type Term struct {
	Kind     TermKind
	Name     string
	Database string
	Stem     string
}

// Type is a parsed accepts or field value specification.
type Type struct {
	Required bool
	Terms    []Term
	Set      bool
	Line     int
}

// IsBlank reports whether t carries neither required nor any type alternatives.
func (t Type) IsBlank() bool {
	return !t.Required && len(t.Terms) == 0
}

// Accepts holds one scalar Type or a list of Types (for multi-argument data_functions).
type Accepts []Type

// FieldMap is an ordered mapping of field keys to Types that validates every key name.
type FieldMap Ordered[Type]

// KeyKind classifies how a database extracts definition keys.
type KeyKind uint8

// KeyKind constants.
const (
	KeyDefault KeyKind = iota
	KeyValue
	KeyOrValue
	KeyField
	KeyFileName
	KeyFirstColumn
	KeyNone
	KeyFrom
	KeyFileNameFrom
	KeyPattern
)

// KeyRule holds a parsed database key extraction rule.
type KeyRule struct {
	Kind      KeyKind
	Name      string
	Databases []string
}

// KeepRule holds a parsed database keep policy (such as "last" or "highest id_override_priority").
type KeepRule struct {
	Policy   string
	Priority string
}

// Relation describes one entry under a database's relations mapping.
type Relation struct {
	Verb    string
	Targets []string
	Amount  string
}

// Picture is one parsed picture path rule from databases.yaml.
type Picture struct {
	Key     string
	Folder  string
	Field   string
	Pattern string
}

// StringList decodes either a single YAML scalar or a YAML sequence of scalars.
type StringList []string

// Pictures decodes a single picture path or a list into parsed Picture rules.
type Pictures []Picture

// EntryModesWord is a validated database entry_modes value.
type EntryModesWord string

// DatabaseKind is a validated database kind value.
type DatabaseKind string

// Color is a validated color of a database or a group: a hue in degrees, a stronger one after
// "deep ", or one of colorWords.
type Color string

// KeepWord is a validated load_order or localization keep value.
type KeepWord string

// DoesWord is a validated entry_modes does value ("add" or "replace").
type DoesWord string

// MissingWord is a validated entry_modes when_missing value ("create", "nothing" or "error").
type MissingWord string

var (
	allowedGameFiles = map[string]bool{
		scriptFile: true, typesFile: true, databasesFile: true, loadOrderFile: true, groupsFile: true,
	}

	sourceLevels = map[string]Source{
		"dump":     {Kind: SourceFacts, Certainty: CertaintyCertain},
		"docs":     {Kind: SourceFacts, Certainty: CertaintyLikely},
		"wiki":     {Kind: SourceFacts, Certainty: CertaintyLikely},
		"observed": {Kind: SourceFacts, Certainty: CertaintyPossible},
	}

	scalarTerms = map[string]bool{
		"boolean": true, "number": true, "date": true, "string": true, "color": true,
	}

	blockTerms = map[string]bool{
		"trigger block": true, "effect block": true, "modifier block": true,
		"formula block": true, "weight block": true, "text block": true,
		"block": true, "open block": true,
	}

	extensibleBlocks = map[string]bool{
		"formula block": true, "weight block": true, "text block": true,
	}

	keepWords = map[string]bool{
		"last": true, "first": true, "last mod": true, "all": true, "joined": true,
	}

	entryModeWords = map[string]bool{
		"all": true, "replace": true, "replace only": true, "none": true,
	}

	doesWords        = map[string]bool{"add": true, "replace": true}
	whenMissingWords = map[string]bool{"create": true, "nothing": true, "error": true}

	databaseKinds = map[string]bool{
		"building": true, "building_group": true, "good": true, "good_category": true,
		"production_method": true, "production_method_group": true, "demand": true,
		"technology": true, "era": true, "event": true, "decision": true,
		"on_action": true, "message": true, "concept": true, "list": true, "modifier": true,
	}

	colorWords = map[string]bool{
		"white": true, "red": true, "yellow": true, "green": true, "blue": true,
	}

	relationVerbs = []string{
		"needs access to",
		"previous level",
		"has resource",
		"unlocked by",
		"next level",
		"has part",
		"part of",
		"produces",
		"consumes",
		"requires",
		"unlocks",
		"employs",
		"boosts",
		"gives",
		"era",
	}

	severityWords = map[Severity]bool{
		SeverityCritical: true, SeverityError: true, SeverityWarning: true, SeverityInfo: true,
	}
)

// UnmarshalYAML decodes a YAML mapping into o in file order, merging existing keys in place.
func (o *Ordered[T]) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("expected a mapping")
	}

	seen := make(map[string]bool, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return errorAt(key, errors.New("expected a scalar key"))
		}

		if seen[key.Value] {
			return errorAt(key, fmt.Errorf("duplicate key %q", key.Value))
		}

		seen[key.Value] = true
		pos := slices.IndexFunc(*o, func(item Named[T]) bool { return item.Name == key.Value })
		if pos < 0 {
			*o = append(*o, Named[T]{Name: key.Value})
			pos = len(*o) - 1
		}

		(*o)[pos].Line = key.Line
		if err := loadItem(value, &(*o)[pos].Item); err != nil {
			return err
		}
	}

	return nil
}

// loadItem decodes node into item. A blank type is stated as one that PMT does not know, and any
// other blank leaves item as it was.
func loadItem[T any](node *yaml.Node, item *T) error {
	if typ, ok := any(item).(*Type); ok && node.Tag == "!!null" {
		*typ = Type{Set: true, Line: node.Line}

		return nil
	}

	return node.Load(item, yaml.WithKnownFields(), yaml.WithUniqueKeys())
}

// errorAt puts err at node's line, for a fault that is not on the first line of what is decoded.
func errorAt(node *yaml.Node, err error) error {
	mark := yaml.Mark{Line: node.Line, Column: node.Column}

	return &yaml.LoadErrors{Errors: []*yaml.LoadError{
		yaml.NewLoadError(yaml.ConstructorStage, err.Error(), mark, err),
	}}
}

// UnmarshalYAML decodes a fields mapping and validates every key.
func (f *FieldMap) UnmarshalYAML(node *yaml.Node) error {
	if err := (*Ordered[Type])(f).UnmarshalYAML(node); err != nil {
		return err
	}

	for i := 0; i < len(node.Content); i += 2 {
		if err := validateFieldKey(node.Content[i].Value); err != nil {
			return errorAt(node.Content[i], err)
		}
	}

	return nil
}

func validateFieldKey(key string) error {
	switch {
	case key == "*", key == "any number", key == "any date":
		return nil

	case strings.HasPrefix(key, "key from "):
		db := strings.TrimSpace(strings.TrimPrefix(key, "key from "))
		if !isIdent(db) {
			return fmt.Errorf("invalid database %q in field key %q", db, key)
		}

		return nil

	case strings.Contains(key, "*"):
		return fmt.Errorf("wildcard '*' cannot appear beside other characters in field key %q", key)

	case !isIdent(key):
		return fmt.Errorf("invalid field key %q", key)
	}

	return nil
}

// UnmarshalYAML parses a scalar type expression into t.
func (t *Type) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return fmt.Errorf("expected a type string")
	}

	parsed, err := ParseType(node.Value)
	if err != nil {
		return err
	}

	parsed.Set = true
	parsed.Line = node.Line
	*t = parsed

	return nil
}

// UnmarshalYAML decodes either a single type scalar or a list of type scalars for data_functions.
func (a *Accepts) UnmarshalYAML(node *yaml.Node) (err error) {
	*a, err = loadList[Type](node)

	return err
}

// loadList decodes a list, or a single item as a list of one.
func loadList[T any](node *yaml.Node) ([]T, error) {
	items := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		items = node.Content
	}

	list := make([]T, len(items))
	for pos, item := range items {
		if err := loadItem(item, &list[pos]); err != nil {
			return nil, err
		}
	}

	return list, nil
}

// UnmarshalText parses a source word ("dump", "docs", "wiki" or "observed").
func (s *Source) UnmarshalText(text []byte) error {
	val := strings.TrimSpace(string(text))
	parsed, ok := sourceLevels[val]
	if !ok {
		return fmt.Errorf("unknown source %q", val)
	}

	*s = parsed

	return nil
}

// UnmarshalText parses a severity word ("critical", "error", "warning" or "info").
func (s *Severity) UnmarshalText(text []byte) error {
	sev := Severity(strings.TrimSpace(string(text)))
	if !severityWords[sev] {
		return fmt.Errorf("unknown severity %q", string(text))
	}

	*s = sev

	return nil
}

// UnmarshalText parses a database key extraction rule.
func (k *KeyRule) UnmarshalText(text []byte) error {
	parsed, err := ParseKey(string(text))
	if err != nil {
		return err
	}

	*k = parsed

	return nil
}

// UnmarshalText parses a database keep rule ("last", "first", "last mod", "all", "joined" or
// "highest <field>").
func (k *KeepRule) UnmarshalText(text []byte) error {
	trimmed := strings.TrimSpace(string(text))
	if keepWords[trimmed] {
		*k = KeepRule{Policy: trimmed}

		return nil
	}

	if rest, ok := strings.CutPrefix(trimmed, "highest "); ok {
		field := strings.TrimSpace(rest)
		if !isIdent(field) {
			return fmt.Errorf("invalid priority field %q in keep %q", field, trimmed)
		}

		*k = KeepRule{Policy: "highest", Priority: field}

		return nil
	}

	return fmt.Errorf("unknown keep %q", trimmed)
}

// UnmarshalYAML parses a relation scalar ("verb [target [or target]]") or mapping ({relation,
// amount}).
func (r *Relation) UnmarshalYAML(node *yaml.Node) error {
	relation, amount := node, &yaml.Node{}
	if node.Kind == yaml.MappingNode {
		var raw struct {
			Relation yaml.Node `yaml:"relation"`
			Amount   yaml.Node `yaml:"amount"`
		}
		if err := node.Load(&raw, yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
			return err
		}

		relation, amount = &raw.Relation, &raw.Amount
	}

	if relation.Kind != yaml.ScalarNode {
		return errors.New("expected a relation, or a mapping that holds one")
	}

	verb, targets, err := parseRelationValue(relation.Value)
	if err != nil {
		return errorAt(relation, err)
	}

	if amount.Value != "" && amount.Value != "count" && !isIdent(amount.Value) {
		return errorAt(amount, fmt.Errorf("invalid relation amount %q", amount.Value))
	}

	*r = Relation{Verb: verb, Targets: targets, Amount: amount.Value}

	return nil
}

// UnmarshalYAML decodes a scalar or sequence of scalars into s.
func (s *StringList) UnmarshalYAML(node *yaml.Node) (err error) {
	*s, err = loadList[string](node)

	return err
}

// UnmarshalText splits a picture path at its {placeholder} into a key path and folder, or into a
// field and star pattern.
func (p *Picture) UnmarshalText(text []byte) error {
	raw := string(text)
	before, rest, hasPlaceholder := strings.Cut(raw, "{")
	if !hasPlaceholder {
		*p = Picture{Pattern: raw}

		return nil
	}

	name, after, isClosed := strings.Cut(rest, "}")
	folder, isFolder := strings.CutSuffix(before, "/")
	switch {
	case !isClosed || name == "" || strings.Contains(after, "{"):
		return fmt.Errorf("unclosed, empty or second '{' in picture %q", raw)

	case after == "" && (before == "" || isFolder):
		*p = Picture{Key: name, Folder: folder}

	default:
		*p = Picture{Field: name, Pattern: before + "*" + after}
	}

	return nil
}

// UnmarshalYAML decodes a single picture string or a list of picture strings into parsed rules.
func (p *Pictures) UnmarshalYAML(node *yaml.Node) (err error) {
	*p, err = loadList[Picture](node)

	return err
}

// UnmarshalText validates an entry_modes vocabulary word.
func (w *EntryModesWord) UnmarshalText(text []byte) error {
	return decodeWord(w, text, entryModeWords, "entry_modes")
}

// UnmarshalText validates a database kind vocabulary word.
func (w *DatabaseKind) UnmarshalText(text []byte) error {
	return decodeWord(w, text, databaseKinds, "database kind")
}

// UnmarshalText validates a color.
func (c *Color) UnmarshalText(text []byte) error {
	val := string(text)
	hue, err := strconv.Atoi(strings.TrimPrefix(val, "deep "))
	if !colorWords[val] && (err != nil || hue < 0 || hue >= 360) {
		return fmt.Errorf("unknown color %q", val)
	}

	*c = Color(val)

	return nil
}

// UnmarshalText validates a keep vocabulary word.
func (w *KeepWord) UnmarshalText(text []byte) error {
	return decodeWord(w, text, keepWords, "keep")
}

// UnmarshalText validates an entry mode does vocabulary word.
func (w *DoesWord) UnmarshalText(text []byte) error {
	return decodeWord(w, text, doesWords, "does")
}

// UnmarshalText validates an entry mode when_missing vocabulary word.
func (w *MissingWord) UnmarshalText(text []byte) error {
	return decodeWord(w, text, whenMissingWords, "when_missing")
}

func decodeWord[T ~string](dst *T, text []byte, allowed map[string]bool, label string) error {
	val := strings.TrimSpace(string(text))
	if !allowed[val] {
		return fmt.Errorf("unknown %s %q", label, val)
	}

	*dst = T(val)

	return nil
}

// ParseType parses an accepts or field value type string into a Type.
func ParseType(raw string) (Type, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Type{}, nil
	}

	var parsed Type
	if trimmed == "required" {
		parsed.Required = true

		return parsed, nil
	}

	if rest, ok := strings.CutPrefix(trimmed, "required "); ok {
		parsed.Required = true
		trimmed = strings.TrimSpace(rest)
	}

	parts := splitOr(trimmed)
	hasList := false
	for _, part := range parts {
		term, err := parseTerm(part)
		if err != nil {
			return Type{}, err
		}

		if term.Kind == TermList {
			if hasList {
				return Type{}, fmt.Errorf("type %q lists more than one 'list of keys from'", raw)
			}

			hasList = true
		}

		parsed.Terms = append(parsed.Terms, term)
	}

	return parsed, nil
}

func parseTerm(part string) (Term, error) {
	part = strings.TrimSpace(part)
	if part == "" {
		return Term{}, fmt.Errorf("empty type alternative")
	}

	if strings.HasPrefix(part, `"`) || strings.HasSuffix(part, `"`) {
		if len(part) < 2 || !strings.HasPrefix(part, `"`) || !strings.HasSuffix(part, `"`) {
			return Term{}, fmt.Errorf("unclosed quoted word %q", part)
		}

		word := part[1 : len(part)-1]
		if word == "" || strings.Contains(word, `"`) {
			return Term{}, fmt.Errorf("invalid quoted word %q", part)
		}

		return Term{Kind: TermLiteral, Name: word}, nil
	}

	switch {
	case scalarTerms[part]:
		return Term{Kind: TermScalar, Name: part}, nil

	case blockTerms[part]:
		return Term{Kind: TermBlock, Name: part}, nil

	case part == "scope":
		return Term{Kind: TermScope}, nil

	case part == "file path":
		return Term{Kind: TermFilePath}, nil

	case part == "anything":
		return Term{Kind: TermAny}, nil

	case strings.HasPrefix(part, "key from "):
		return parseRefTerm(TermRef, strings.TrimPrefix(part, "key from "))

	case strings.HasPrefix(part, "new key in "):
		return parseRefTerm(TermNewRef, strings.TrimPrefix(part, "new key in "))

	case strings.HasPrefix(part, "earlier key from "):
		return parseRefTerm(TermEarlierRef, strings.TrimPrefix(part, "earlier key from "))

	case strings.HasPrefix(part, "list of keys from "):
		db := strings.TrimSpace(strings.TrimPrefix(part, "list of keys from "))
		if !isIdent(db) {
			return Term{}, fmt.Errorf("invalid database %q in %q", db, part)
		}

		return Term{Kind: TermList, Database: db}, nil

	case isIdent(part):
		return Term{Kind: TermNamed, Name: part}, nil
	}

	return Term{}, fmt.Errorf("unknown type %q", part)
}

func parseRefTerm(kind TermKind, rest string) (Term, error) {
	rest = strings.TrimSpace(rest)
	db, stem, hasAs := strings.Cut(rest, " as ")
	db = strings.TrimSpace(db)
	if !isIdent(db) {
		return Term{}, fmt.Errorf("invalid database %q", db)
	}

	if hasAs {
		stem = strings.TrimSpace(stem)
		if !strings.Contains(stem, "*") || strings.ContainsAny(stem, " \t") {
			return Term{}, fmt.Errorf("invalid key stem %q", stem)
		}
	}

	return Term{Kind: kind, Database: db, Stem: stem}, nil
}

// ParseKey parses a database key extraction rule string.
func ParseKey(raw string) (KeyRule, error) {
	trimmed := strings.TrimSpace(raw)
	switch {
	case trimmed == "":
		return KeyRule{}, fmt.Errorf("empty key rule")

	case trimmed == "key or value":
		return KeyRule{Kind: KeyOrValue}, nil

	case trimmed == "value":
		return KeyRule{Kind: KeyValue}, nil

	case trimmed == "file name":
		return KeyRule{Kind: KeyFileName}, nil

	case trimmed == "first column":
		return KeyRule{Kind: KeyFirstColumn}, nil

	case trimmed == "none":
		return KeyRule{Kind: KeyNone}, nil

	case strings.HasPrefix(trimmed, "key from "):
		dbs, err := parseDatabaseList(strings.TrimPrefix(trimmed, "key from "))
		if err != nil {
			return KeyRule{}, err
		}

		return KeyRule{Kind: KeyFrom, Databases: dbs}, nil

	case strings.HasPrefix(trimmed, "file name from "):
		dbs, err := parseDatabaseList(strings.TrimPrefix(trimmed, "file name from "))
		if err != nil {
			return KeyRule{}, err
		}

		return KeyRule{Kind: KeyFileNameFrom, Databases: dbs}, nil

	case strings.Contains(trimmed, " or "):
		return KeyRule{}, fmt.Errorf("invalid 'or' in key rule %q (only 'key or value' is allowed)", raw)

	case strings.HasPrefix(trimmed, "field "):
		field := strings.TrimSpace(strings.TrimPrefix(trimmed, "field "))
		if !isIdent(field) {
			return KeyRule{}, fmt.Errorf("invalid field %q in key rule", field)
		}

		return KeyRule{Kind: KeyField, Name: field}, nil

	case strings.Contains(trimmed, "*"):
		if strings.ContainsAny(trimmed, " \t") {
			return KeyRule{}, fmt.Errorf("invalid key pattern %q", trimmed)
		}

		return KeyRule{Kind: KeyPattern, Name: trimmed}, nil
	}

	return KeyRule{}, fmt.Errorf("unknown key rule %q", raw)
}

func parseDatabaseList(raw string) ([]string, error) {
	parts := strings.Split(raw, " or ")
	dbs := make([]string, 0, len(parts))
	for _, part := range parts {
		db := strings.TrimSpace(part)
		if !isIdent(db) {
			return nil, fmt.Errorf("invalid database %q", db)
		}

		dbs = append(dbs, db)
	}

	return dbs, nil
}

func parseRelationValue(raw string) (string, []string, error) {
	trimmed := strings.TrimSpace(raw)
	for _, verb := range relationVerbs {
		if trimmed == verb {
			return verb, nil, nil
		}

		if rest, ok := strings.CutPrefix(trimmed, verb+" "); ok {
			dbs, err := parseDatabaseList(rest)
			if err != nil {
				return "", nil, fmt.Errorf("relation %q: %w", raw, err)
			}

			return verb, dbs, nil
		}
	}

	return "", nil, fmt.Errorf("unknown relation %q", raw)
}

func splitOr(text string) []string {
	var parts []string
	inQuote := false
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			inQuote = !inQuote

			continue
		}

		if !inQuote && strings.HasPrefix(text[i:], " or ") {
			parts = append(parts, text[start:i])
			i += 3
			start = i + 1
		}
	}

	return append(parts, text[start:])
}

func isIdent(word string) bool {
	if word == "" {
		return false
	}

	for _, r := range word {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-'
		if !valid {
			return false
		}
	}

	return true
}

func decodeGame(fsys fs.FS, gameID string) (*GameFacts, error) {
	for _, dir := range []string{sharedDir, gameID} {
		if err := checkFolderFiles(fsys, dir); err != nil {
			return nil, err
		}
	}

	names := typeNames{blocks: make(map[string]bool), enums: make(map[string]bool)}
	types, err := loadLayers(fsys, gameID, typesFile, names.checkTypes)
	if err != nil {
		return nil, err
	}

	script, err := loadLayers(fsys, gameID, scriptFile, names.checkScript)
	if err != nil {
		return nil, err
	}

	groups, err := loadLayers(fsys, gameID, groupsFile, checkGroups)
	if err != nil {
		return nil, err
	}

	order, _ := groups.Order.Lookup(gameID)
	for _, name := range order {
		group, _ := groups.Groups.Lookup(name)
		names.groups = append(names.groups, Named[DatabaseGroup]{Name: name, Item: group})
	}

	dbs, err := loadLayers(fsys, gameID, databasesFile, names.checkDatabases)
	if err != nil {
		return nil, err
	}

	lo, err := loadLayers(fsys, gameID, loadOrderFile, checkLoadOrder)
	if err != nil {
		return nil, err
	}

	for i := range lo.EntryModes {
		lo.EntryModes[i].Item.Word = lo.EntryModes[i].Name
		lo.EntryModes[i].Item.Order = i + 1
	}

	return &GameFacts{
		Game:      gameID,
		Script:    script,
		Types:     types,
		Groups:    names.groups,
		Databases: dbs.Databases,
		LoadOrder: lo,
	}, nil
}

func checkFolderFiles(fsys fs.FS, dir string) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !allowedGameFiles[entry.Name()] {
			return fmt.Errorf("%s/%s: unexpected file", dir, entry.Name())
		}
	}

	return nil
}

// loadLayers reads the shared file called name and the game's over it. Each is checked as it is
// read, alone and merged with those before it.
func loadLayers[T any](
	fsys fs.FS, gameID, name string, check func(file string, layer, merged T) error,
) (T, error) {
	var merged T
	for _, dir := range []string{sharedDir, gameID} {
		file := path.Join(dir, name)
		data, err := fs.ReadFile(fsys, file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return merged, err
		}

		var layer T
		if err := cmp.Or(loadSingleYAML(data, &layer), loadSingleYAML(data, &merged)); err != nil {
			return merged, fmt.Errorf("%s: %w", file, err)
		}

		if err := check(file, layer, merged); err != nil {
			return merged, err
		}
	}

	return merged, nil
}

func loadSingleYAML(data []byte, dst any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}

		return err
	}

	var extra yaml.Node
	err := dec.Decode(&extra)
	if !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}

		return errorAt(&extra, errors.New("unexpected second YAML document"))
	}

	return doc.Load(dst, yaml.WithKnownFields(), yaml.WithUniqueKeys())
}

func isBuiltinTypeName(name string) bool {
	return scalarTerms[name] || blockTerms[name] ||
		name == "scope" || name == "file path" || name == "anything"
}

// typeNames holds what the files read so far declare: the blocks and enums a type may name, and the
// groups a database may.
type typeNames struct {
	blocks, enums map[string]bool
	groups        Ordered[DatabaseGroup]
}

func (n typeNames) checkTypes(file string, layer, merged TypesFile) error {
	for _, enum := range layer.Enums {
		switch {
		case isBuiltinTypeName(enum.Name):
			return fmt.Errorf("%s:%d: enum %q uses a built-in type name", file, enum.Line, enum.Name)

		case n.blocks[enum.Name]:
			return fmt.Errorf("%s:%d: enum %q is already declared as a block", file, enum.Line, enum.Name)

		case len(enum.Item) == 0:
			return fmt.Errorf("%s:%d: enum %q is empty", file, enum.Line, enum.Name)
		}

		n.enums[enum.Name] = true
	}

	for _, block := range layer.Blocks {
		switch {
		case isBuiltinTypeName(block.Name) && !extensibleBlocks[block.Name]:
			return fmt.Errorf("%s:%d: block %q uses a built-in type name", file, block.Line, block.Name)

		case n.enums[block.Name]:
			return fmt.Errorf("%s:%d: block %q is already declared as an enum", file, block.Line, block.Name)
		}

		n.blocks[block.Name] = true
	}

	for _, block := range layer.Blocks {
		full, _ := merged.Blocks.Lookup(block.Name)
		if err := n.checkShape(file, block.Line, block.Name, block.Item.ShapeSpec, full.Source); err != nil {
			return err
		}
	}

	return nil
}

func (n typeNames) checkScript(file string, layer, merged ScriptFile) error {
	full := merged.entrySections()
	for i, section := range layer.entrySections() {
		for _, item := range section {
			entry, _ := full[i].Lookup(item.Name)
			if err := n.checkEntry(file, item.Line, item.Name, item.Item, entry); err != nil {
				return err
			}
		}
	}

	for _, item := range layer.Iterators {
		iterator, _ := merged.Iterators.Lookup(item.Name)
		if err := n.checkEntry(file, item.Line, item.Name, item.Item.Entry, iterator.Entry); err != nil {
			return err
		}
	}

	for _, item := range layer.DataFunctions {
		function, _ := merged.DataFunctions.Lookup(item.Name)
		switch {
		case len(function.Accepts) == 0 && function.Description == "":
			return fmt.Errorf("%s:%d: %q has no accepts or description", file, item.Line, item.Name)

		case function.Source.Kind == 0:
			return fmt.Errorf("%s:%d: %q is missing \"source\"", file, item.Line, item.Name)
		}

		if err := n.checkNames(file, item.Item.Accepts...); err != nil {
			return err
		}
	}

	return nil
}

func checkGroups(file string, layer, merged GroupsFile) error {
	for _, game := range layer.Order {
		for _, name := range game.Item {
			if _, ok := merged.Groups.Lookup(name); !ok {
				return fmt.Errorf("%s:%d: %s shows an unknown group %q", file, game.Line, game.Name, name)
			}
		}
	}

	return nil
}

func (n typeNames) checkDatabases(file string, layer, merged DatabasesFile) error {
	for _, db := range layer.Databases {
		if _, ok := n.groups.Lookup(db.Item.Group); !ok && db.Item.Group != "" {
			return fmt.Errorf("%s:%d: %q is in an unknown group %q", file, db.Line, db.Name, db.Item.Group)
		}

		full, _ := merged.Databases.Lookup(db.Name)
		if !full.statesType() && full.Source.Kind != 0 {
			return fmt.Errorf("%s:%d: %q has \"source\" without \"accepts\" or \"fields\"", file, db.Line, db.Name)
		}

		if err := n.checkShape(file, db.Line, db.Name, db.Item.ShapeSpec, full.Source); err != nil {
			return err
		}

		for _, rel := range db.Item.Relations {
			if strings.Contains(rel.Name, " ") && rel.Name != "written inside" && rel.Name != "same key" {
				return fmt.Errorf("%s:%d: relation field %q cannot contain spaces", file, rel.Line, rel.Name)
			}
		}
	}

	return nil
}

func (n typeNames) checkEntry(file string, line int, name string, layer, merged Entry) error {
	if merged.Description != "" && merged.Source.Kind == 0 {
		return fmt.Errorf("%s:%d: %q is missing \"source\"", file, line, name)
	}

	return n.checkShape(file, line, name, layer.ShapeSpec, merged.Source)
}

func (n typeNames) checkShape(file string, line int, name string, shape ShapeSpec, src Source) error {
	if shape.statesType() && src.Kind == 0 {
		return fmt.Errorf("%s:%d: %q is missing \"source\"", file, line, name)
	}

	if err := n.checkNames(file, shape.Accepts); err != nil {
		return err
	}

	for _, field := range shape.Fields {
		if err := n.checkNames(file, field.Item); err != nil {
			return err
		}
	}

	return nil
}

func (n typeNames) checkNames(file string, types ...Type) error {
	for _, t := range types {
		for _, term := range t.Terms {
			if term.Kind == TermNamed && !n.blocks[term.Name] && !n.enums[term.Name] {
				return fmt.Errorf("%s:%d: unknown block or enum %q", file, t.Line, term.Name)
			}
		}
	}

	return nil
}

// UnmarshalYAML decodes the sections of a load_order.yaml, each with the line of its key.
func (l *LoadOrderFile) UnmarshalYAML(node *yaml.Node) error {
	type sections LoadOrderFile
	if err := node.Load((*sections)(l), yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
		return err
	}

	for _, key := range node.Content {
		switch key.Value {
		case "load_order":
			l.LoadOrder.Line = key.Line
		case "localization":
			l.Localization.Line = key.Line
		}
	}

	return nil
}

func checkLoadOrder(file string, layer, merged LoadOrderFile) error {
	lo := layer.LoadOrder
	if (lo.Keep != "" || lo.EntryModesIn != "" || lo.Source.Kind != 0) && merged.LoadOrder.Source.Kind == 0 {
		return fmt.Errorf("%s:%d: load_order is missing \"source\"", file, lo.Line)
	}

	for _, mode := range layer.EntryModes {
		full, _ := merged.EntryModes.Lookup(mode.Name)
		if full.Does == "" || full.WhenMissing == "" || full.Source.Kind == 0 {
			return fmt.Errorf("%s:%d: entry mode %q must set does, when_missing and source", file, mode.Line, mode.Name)
		}
	}

	loc := layer.Localization
	hasLoc := loc.Keep != "" || len(loc.ReplaceFolders) > 0 || loc.RequiresReplaceFolder || loc.Source.Kind != 0
	if hasLoc && merged.Localization.Source.Kind == 0 {
		return fmt.Errorf("%s:%d: localization is missing \"source\"", file, loc.Line)
	}

	return nil
}

func decodePMT(fsys fs.FS, file string) (*PMT, error) {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return nil, err
	}

	var doc struct {
		Checks Ordered[Check] `yaml:"checks"`
		Labels Ordered[Label] `yaml:"labels"`
	}
	if err := loadSingleYAML(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	labels := make(map[string]bool, len(doc.Labels))
	for _, item := range doc.Labels {
		if item.Item.Label == "" && item.Item.Description == "" {
			return nil, fmt.Errorf("%s:%d: label %q must set label or description", file, item.Line, item.Name)
		}

		labels[item.Name] = true
	}

	checks := make([]Check, 0, len(doc.Checks))
	for _, item := range doc.Checks {
		check := item.Item
		check.Code = item.Name
		if check.Label == "" || check.Description == "" || check.Message == "" || check.Advice == "" {
			return nil, fmt.Errorf("%s:%d: check %q is missing a required field", file, item.Line, item.Name)
		}

		if check.Topic != "" && !labels["topic."+check.Topic] {
			return nil, fmt.Errorf("%s:%d: check %q references unknown topic %q", file, item.Line, item.Name, check.Topic)
		}

		checks = append(checks, check)
	}

	return &PMT{Checks: checks, Labels: doc.Labels}, nil
}
