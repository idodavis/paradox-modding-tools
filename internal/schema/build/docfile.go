package build

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// docfile.go reads the doc files a game ships beside its script, as CK3's _traits.info, into the
// fields of the databases they describe. A doc file's sentences are no script a parser could read,
// so it is read a line at a time, by the pattern of each line.

// A docType is what one of the types the doc files write means, as bool or localization key.
type docType struct {
	ValueType schema.ValueType

	// Database is the database a key of the type is in, and Shape what a block of the type holds.
	// Each is "" where the type does not say.
	Database string
	Shape    schema.Shape

	// Values is whether a script value may stand for the number.
	Values bool
}

// A docTypeTerm is a type a doc file writes, in lower-case words, as localization key.
type docTypeTerm string

// docTypes holds what each type the doc files of the three games write means.
var docTypes = map[docTypeTerm]docType{
	"bool":    {ValueType: schema.ValueTypeBoolean},
	"boolean": {ValueType: schema.ValueTypeBoolean},
	"yes/no":  {ValueType: schema.ValueTypeBoolean},

	"int":         {ValueType: schema.ValueTypeNumber},
	"integer":     {ValueType: schema.ValueTypeNumber},
	"int32":       {ValueType: schema.ValueTypeNumber},
	"number":      {ValueType: schema.ValueTypeNumber},
	"float":       {ValueType: schema.ValueTypeNumber},
	"decimal":     {ValueType: schema.ValueTypeNumber},
	"fixed point": {ValueType: schema.ValueTypeNumber},

	"value":                {ValueType: schema.ValueTypeNumber, Values: true, Shape: schema.ShapeValue},
	"script value":         {ValueType: schema.ValueTypeNumber, Values: true, Shape: schema.ShapeValue},
	"scripted value":       {ValueType: schema.ValueTypeNumber, Values: true, Shape: schema.ShapeValue},
	"scripted value int32": {ValueType: schema.ValueTypeNumber},

	"date": {ValueType: schema.ValueTypeDate},

	"string":     {ValueType: schema.ValueTypeText},
	"text":       {ValueType: schema.ValueTypeText},
	"name":       {ValueType: schema.ValueTypeText},
	"identifier": {ValueType: schema.ValueTypeText},

	"localization key": {ValueType: schema.ValueTypeReference, Database: schema.Localization},
	"loc key":          {ValueType: schema.ValueTypeReference, Database: schema.Localization},
	"localisation key": {ValueType: schema.ValueTypeReference, Database: schema.Localization},

	"database key":           {ValueType: schema.ValueTypeReference},
	"key":                    {ValueType: schema.ValueTypeReference},
	"array of database keys": {ValueType: schema.ValueTypeReference},

	"string path": {ValueType: schema.ValueTypeReference, Database: schema.File},
	"path":        {ValueType: schema.ValueTypeReference, Database: schema.File},
	"texture":     {ValueType: schema.ValueTypeReference, Database: schema.File},
	"file":        {ValueType: schema.ValueTypeReference, Database: schema.File},

	"color": {ValueType: schema.ValueTypeColor},

	"trigger":  {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeTriggers},
	"triggers": {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeTriggers},
	"effect":   {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeEffects},
	"effects":  {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeEffects},

	"dynamic description": {ValueType: schema.ValueTypeUnknown, Shape: schema.ShapeDescription},

	"modifier":    {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeModifiers},
	"modifiers":   {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeModifiers},
	"modifier(s)": {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeModifiers},

	"block":         {ValueType: schema.ValueTypeBlock},
	"mtth":          {ValueType: schema.ValueTypeBlock},
	"scripted cost": {ValueType: schema.ValueTypeBlock},
	"cost":          {ValueType: schema.ValueTypeBlock},
	"vector 2":      {ValueType: schema.ValueTypeBlock},
	"vector2":       {ValueType: schema.ValueTypeBlock},

	"scaled and triggered modifier": {ValueType: schema.ValueTypeBlock, Shape: schema.ShapeModifiers},

	// the doc files say a path, but the files write an animation's key
	"path to animation": {ValueType: schema.ValueTypeReference, Database: "gfx/portraits/portrait_animations"},

	// the doc files write it above a block of triggers, so it says nothing of what the block holds
	"effect group": {ValueType: schema.ValueTypeBlock},
}

// lookupDocType returns what a type a doc file or a dump's example writes means, in any casing, as
// LocalizationKey or localization_key. It returns false for a type PMT does not know.
func lookupDocType(term string) (docType, bool) {
	written, ok := docTypes[docTypeTerm(schema.ToPhrase(term))]

	return written, ok
}

// readDocFiles reads each doc file of the install into the database it describes. What an earlier
// doc file says is kept over a later one. A doc file in a folder below its database's describes
// only part of it, so its opening sentences do not become the database's hover text. It returns an
// error where a doc file cannot be read.
func readDocFiles(gameSchema *schema.Schema, dialect *schema.Dialect, installFolder string, list []files.File, folders []string) error {
	for _, file := range list {
		databaseName, isPartial, ok := findDocDatabase(file.RelativePath, folders)
		database := gameSchema.Databases[databaseName]
		if !ok || database == nil {
			continue
		}

		text, err := files.ReadText(file.Path)
		if err != nil {
			return err
		}

		reader, ok := parseDocFile(gameSchema, text.Text, file.RelativePath, database.Declaration)
		if !ok {
			continue
		}

		if isPartial {
			reader.description = nil
		}

		docFile, _ := files.ToRelativePath(installFolder, file.Path)
		reader.fillDatabase(dialect, database, docFile)
		if !isPartial && database.DocFile == "" {
			database.DocFile = docFile
		}
	}

	return nil
}

// docFileTerms are the terms that make a .txt file a doc file where its name holds one.
var docFileTerms = []string{"readme", "info", "example", "examples", "template", "help", "documentation"}

// findDocDatabase returns the database a doc file describes: that of its folder, else of a folder
// above, else of the folder named as the file is. isPartial is set for a doc file below its
// database's folder, which describes only part of it. It returns false for a file that is no doc
// file, and where no database fits.
func findDocDatabase(relativePath string, folders []string) (database string, isPartial, ok bool) {
	base := strings.ToLower(path.Base(relativePath))
	stem, extension := strings.TrimSuffix(base, path.Ext(base)), path.Ext(base)
	terms := strings.FieldsFunc(stem, func(r rune) bool { return !unicode.IsLetter(r) })
	isNamed := slices.ContainsFunc(terms, func(term string) bool { return slices.Contains(docFileTerms, term) })
	if extension != ".info" && extension != ".md" && !strings.HasPrefix(base, "readme") && (extension != ".txt" || !isNamed) {
		return "", false, false
	}

	var above []string
	for folder := path.Dir(relativePath); folder != "."; folder = path.Dir(folder) {
		above = append(above, folder)
	}

	// the doc file's own folder, each folder above it, then the folder named as the file is
	for position, tried := range append(above, path.Dir(relativePath)+"/"+strings.TrimLeft(stem, "_")) {
		fitting := slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
			return tried != folder && !strings.HasSuffix(tried, "/"+folder)
		})
		if len(fitting) > 0 {
			longest := slices.MaxFunc(fitting, func(first, second string) int { return len(first) - len(second) })

			return schema.ToDatabase(longest), position > 0 && position < len(above), true
		}
	}

	return "", false, false
}

// A docList is the list a line such as "Possible values:" opens for the field above it.
type docList uint8

// The lists a doc file opens. The zero docList is none.
const (
	docListChoices docList = iota + 1
	docListScopes
)

// A docReader reads one doc file a line at a time.
type docReader struct {
	gameSchema *schema.Schema

	// root holds the fields the doc file writes at its top, and blocks the field of each block open
	// at the line being read.
	root   *schema.Field
	blocks []*schema.Field

	// current is the field the next sentences describe, nil before the first field.
	current *schema.Field

	// header is the key a "### Brief:" header names, until a statement of that key follows it.
	// isHeader is whether current came from such a header that nothing has followed yet.
	header   string
	isHeader bool

	// comments are the sentences since the last statement, which describe the next one.
	comments []string

	// list is the list the last colon line opened, which the items under it belong to.
	list docList

	// description holds the sentences before the first field, up to the first blank line. They
	// describe the database as a whole. hasFields is whether any field has been read, and
	// isDescribed whether a blank line has ended the opening sentences.
	description []string
	hasFields   bool
	isDescribed bool

	// scriptLines and sentenceLines count the lines of script and of sentences, which tell a data
	// file from a doc file.
	scriptLines   int
	sentenceLines int
}

// parseDocFile reads one doc file. It returns false for a file that is data and no doc file: one
// with no sentence and no comment, or a .txt file with more lines of script than of sentences.
func parseDocFile(gameSchema *schema.Schema, text, relativePath string, declaration schema.Declaration) (*docReader, bool) {
	reader := &docReader{gameSchema: gameSchema, root: &schema.Field{}}

	// where each file is one definition, the doc file is read as already inside that definition
	if declaration.DefinedBy == schema.DefinedByFile {
		reader.blocks = []*schema.Field{reader.root}
	}

	isMarkdown := strings.EqualFold(path.Ext(relativePath), ".md")
	for line := range strings.Lines(text) {
		reader.readLine(line, isMarkdown && strings.HasPrefix(line, "#"))
	}

	reader.closeHeader()
	isScript := strings.EqualFold(path.Ext(relativePath), ".txt") && reader.sentenceLines < reader.scriptLines
	if reader.sentenceLines == 0 && !strings.Contains(text, "#") || isScript {
		return nil, false
	}

	return reader, true
}

// fillDatabase gives a database what one doc file says: its hover text, the doc file's path and
// its fields. What the database already says is kept. A database of triggers, effects or a script
// value takes no fields, since its keys are script the walk reads as such.
func (d *docReader) fillDatabase(dialect *schema.Dialect, database *schema.Database, docFile string) {
	definition := database.Field
	definition.Cause = cmp.Or(definition.Cause, d.root.Cause)
	if description := strings.Join(d.description, " "); description != "" && !definition.Description.IsStated() {
		definition.Description.Resolve(description, schema.SourceDocFiles)
		database.DocFile = docFile
	}

	switch database.Declaration.Shape {
	case schema.ShapeTriggers, schema.ShapeEffects, schema.ShapeValue:
		return
	}

	takeDocFields(dialect, definition, d.root, "", cmp.Or(database.Declaration.Shape, schema.ShapeFields))
}

// takeDocFields gives a field the keys a doc file wrote under it, and each key the keys under it in
// turn, stopping at a key whose block holds script.
func takeDocFields(dialect *schema.Dialect, field, docField *schema.Field, holder string, shape schema.Shape) {
	for key, child := range docField.Children {
		taken := field.BuildChild(key, schema.SourceDocFiles)
		taken.Take(child.Facts)
		if !holdsScript(dialect, shape, holder, key, child) {
			// what a block below a definition's own holds is not known
			takeDocFields(dialect, taken, child, key, schema.ShapeUnknown)
		}
	}
}

// holdsScript reports whether the block of a doc file's key holds script rather than fields of its
// own.
func holdsScript(dialect *schema.Dialect, shape schema.Shape, holder, key string, field *schema.Field) bool {
	isBlock := len(field.Children) > 0 || field.Value.Value.ValueType == schema.ValueTypeBlock
	keyword, ok := dialect.LookupKeyword(shape, holder, key, isBlock)

	return field.Shape.IsStated() || field.Value.Value.ValueType == schema.ValueTypeNumber || ok && keyword.Shape != ""
}

// The lines a doc file is made of. hashRun is the #s that open a line. headingLine is a title or a
// rule, as "== Fields ==" and "-----" are. briefLine is a header that names a field, as "###
// Brief: key (type)". statementLine is script, as key = value, and braceLine holds only braces.
// colonLine is "Title: text", fieldLine is "key: text", and bulletLine is an item of a list.
var (
	hashRun       = regexp.MustCompile(`^(?:#+\s*)+`)
	headingLine   = regexp.MustCompile(`^(=+ *[^=]* *=+|[-=#*_|]{3,}|[A-Z][A-Z0-9 _/:-]{2,}|-[a-z_]+(=<[^>]*>)?)$`)
	briefLine     = regexp.MustCompile(`(?i)^brief\s*[:=]?\s*([A-Za-z_][A-Za-z0-9_.]*)\s*(?:-[^(]*)?(?:\(\s*([^)]*)\))?`)
	statementLine = regexp.MustCompile(`^(<[^>]+>(?:\.<[^>]+>)*|\$\w+\$|\w+:[\w@.]+|\w+(?:/\w+)+|[A-Za-z_@][A-Za-z0-9_.'-]*|\d[0-9.]*)\s*(?:\?=|==|<=|>=|=|<|>)\s*(.*)$`)
	braceLine     = regexp.MustCompile(`^[{}. ]+$`)
	colonLine     = regexp.MustCompile(`^([A-Z][A-Za-z ]{1,24}|format):\s*(.*)$`)
	fieldLine     = regexp.MustCompile(`^([a-z_][a-z0-9_]*):\s+(\S.*)$`)
	bulletLine    = regexp.MustCompile(`^[-*]\s+(.*)$`)
)

// readLine reads one line of a doc file as the line it is. An item of a list that writes a
// statement is read as the statement. root = character says the scope a definition starts in,
// which PMT does not take from a doc file: it is read as a sentence.
func (d *docReader) readLine(line string, isHeading bool) {
	line = strings.TrimSpace(line)
	text := strings.TrimSpace(hashRun.ReplaceAllString(line, ""))
	script, comment := splitComment(text)
	statement := statementLine.FindStringSubmatch(script)
	if bullet := bulletLine.FindStringSubmatch(script); statement == nil && bullet != nil {
		statement = statementLine.FindStringSubmatch(bullet[1])
	}

	isRoot := statement != nil && strings.EqualFold(statement[1], schema.EventTargetRoot)
	if isRoot {
		d.root.Cause = schema.CauseDocFileScope
	}

	isStatement := statement != nil && !isRoot && !isSentence(statement[1], statement[2])
	opens := strings.Count(script, "{") - strings.Count(script, "}")
	d.countLine(line, isStatement || braceLine.MatchString(script))

	switch {
	case line == "":
		d.comments, d.list = nil, 0
		d.isDescribed = d.isDescribed || len(d.description) > 0

	case text == "": // only hashes

	case strings.HasPrefix(line, "#") && briefLine.MatchString(text):
		d.readBrief(text)

	case isStatement:
		value, rest := splitValue(strings.TrimSpace(statement[2]))
		d.readStatement(statement[1], value, strings.TrimSpace(rest+" "+comment), opens)

	case braceLine.MatchString(script):
		d.readStatement("", "", "", opens)

	case isHeading || headingLine.MatchString(text):
		d.comments, d.list = nil, 0

	case strings.HasPrefix(text, "scope:"):
		d.readSentence(text)

	case colonLine.MatchString(text):
		colon := colonLine.FindStringSubmatch(text)
		d.readColonLine(colon[1], colon[2])

	case fieldLine.MatchString(text):
		field := fieldLine.FindStringSubmatch(text)
		d.readField(field[1], field[2])
		d.comments = nil

	case bulletLine.MatchString(text):
		d.readBullet(bulletLine.FindStringSubmatch(text)[1])

	default:
		d.readSentence(text)
	}
}

// splitComment splits a line at its first # outside quotes into the script before it and the
// comment after it.
func splitComment(line string) (script, comment string) {
	isQuoted := false
	for position := range len(line) {
		switch line[position] {
		case '"':
			isQuoted = !isQuoted
		case '#':
			if !isQuoted {
				return strings.TrimSpace(line[:position]), strings.TrimSpace(line[position+1:])
			}
		}
	}

	return line, ""
}

// isSentence reports whether a line written as a statement is a sentence about one, as
// scope:actor = the actor is.
func isSentence(key, value string) bool {
	return strings.ContainsAny(key, ":/$") && !strings.HasPrefix(value, "{")
}

// countLine counts a line as script or as a sentence. A line that starts with # is a sentence.
func (d *docReader) countLine(line string, isScript bool) {
	switch {
	case line == "":
	case isScript && !strings.HasPrefix(line, "#"):
		d.scriptLines++
	default:
		d.sentenceLines++
	}
}

// readBrief reads a header that names a field and its type, as "### Brief: key (type)". The
// sentences after it describe the field until a statement follows.
func (d *docReader) readBrief(text string) {
	brief := briefLine.FindStringSubmatch(text)
	d.closeHeader()
	field := &schema.Field{}
	resolveType(field, brief[2])
	d.current, d.isHeader, d.header, d.comments, d.list = field, true, brief[1], nil, 0
}

// closeHeader gives what the last header said to the field of its key, where no statement of that
// key followed it.
func (d *docReader) closeHeader() {
	if d.header != "" {
		d.buildTopField(d.header).Take(d.current.Facts)
		d.header = ""
	}
}

// buildTopField returns the doc file's field of a key at its top, adding it where the doc file has
// not written it yet, and notes that the fields have begun.
func (d *docReader) buildTopField(key string) *schema.Field {
	d.hasFields = true

	return d.root.BuildChild(key, schema.SourceDocFiles)
}

// splitValue splits the text after a key into the value and the words after it. A block or a
// quoted text is all value; otherwise the value is a <placeholder> or the first word.
func splitValue(text string) (value, rest string) {
	if strings.HasPrefix(text, "{") || strings.HasPrefix(text, `"`) {
		return text, ""
	}

	if strings.HasPrefix(text, "<") {
		if end := strings.Index(text, ">"); end > 0 {
			return text[:end+1], strings.TrimSpace(text[end+1:])
		}
	}

	value, rest, _ = strings.Cut(text, " ")

	return value, strings.TrimSpace(rest)
}

// docDateKey is the key the doc files write for a block under a date.
const docDateKey = "date"

// readStatement reads a line of script as a field of its block, described by the sentences before
// it. opens is how many more blocks the line opens than it closes. A block opened at the doc
// file's top is the definition itself and makes no field, and nor does a key that stands for keys.
func (d *docReader) readStatement(key, value, text string, opens int) {
	d.hasFields = true
	holder := d.root
	if len(d.blocks) > 0 {
		holder = d.blocks[len(d.blocks)-1]
	}

	isDefinition := len(d.blocks) == 0 && (opens > 0 || strings.HasPrefix(value, "{"))
	field := holder
	if key != "" && !isDefinition && !isStandIn(key) {
		childKey := key
		if jomini.Classify(childKey).IsNumberKey() || childKey == docDateKey {
			childKey = jomini.NumberKey
		}

		if d.header != key {
			d.closeHeader()
		}

		field = holder.BuildChild(childKey, schema.SourceDocFiles)
		if d.header == key {
			field.Take(d.current.Facts)
			d.header = ""
		}

		d.resolveText(field, append(d.comments, text)...)
		d.resolveValue(field, value)
		d.current, d.list = field, 0
	}

	for range max(opens, 0) {
		d.blocks = append(d.blocks, field)
	}

	d.blocks = d.blocks[:max(len(d.blocks)+min(opens, 0), 0)]
	d.comments, d.isHeader = nil, false
}

// isStandIn reports whether a key stands for keys, as <key>, scope:actor, trigger/effect and
// $target$ do.
func isStandIn(key string) bool {
	return strings.HasPrefix(key, "<") || strings.ContainsAny(key, ":/$")
}

// readSentence reads a sentence. Before the first field it is one of the doc file's opening
// sentences, after a header it describes the header's field, and otherwise it describes the next
// statement.
func (d *docReader) readSentence(text string) {
	if !d.hasFields && !d.isDescribed {
		d.description = append(d.description, text)
	}

	if d.isHeader && d.current != nil {
		d.resolveText(d.current, text)

		return
	}

	d.comments = append(d.comments, text)
}

// choiceHeading opens a list of the values a field takes, as "Possible values" does, and
// scopeHeading a list of scopes.
var (
	choiceHeading = regexp.MustCompile(`(?i)^(?:possible|valid|available|allowed|supported) \w+$`)
	scopeHeading  = regexp.MustCompile(`(?i)^(?:supported |available )?scopes?$`)
)

// readColonLine reads a "Title: text" line about the current field: its default, or a heading of a
// list of scopes or of values. Any other is read as a sentence.
func (d *docReader) readColonLine(head, text string) {
	heading := strings.ToLower(head)
	switch {
	case d.current == nil:
		d.readSentence(head + ": " + text)

	case heading == "default":
		resolveDefault(d.current, findTerm(text))

	case scopeHeading.MatchString(heading):
		d.list = docListScopes

	case choiceHeading.MatchString(heading):
		d.list = docListChoices
		resolveChoices(d.current, strings.Split(text, ","), schema.SourceDocFiles)

	default:
		d.readSentence(head + ": " + text)
	}
}

// readField reads a "key: text" line as a field at the top of the doc file, described by the text.
func (d *docReader) readField(key, text string) {
	field := d.buildTopField(key)
	d.resolveText(field, text)
	d.current, d.isHeader = field, false
}

// bulletKey is an item of a list that starts with a key, with or without text after a colon or a
// dash.
var bulletKey = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.]*)\s*(?:[:-]\s+(.*))?$`)

// readBullet reads one item of a list, by the list it falls under.
func (d *docReader) readBullet(bullet string) {
	key, text := "", bullet
	if keyed := bulletKey.FindStringSubmatch(bullet); keyed != nil {
		key, text = keyed[1], keyed[2]
	}

	switch {
	case d.list == docListChoices && d.current != nil:
		resolveChoices(d.current, []string{cmp.Or(key, text)}, schema.SourceDocFiles)
	case d.list == docListScopes && d.current != nil:
		// a scope is no field
	case key != "" && text != "" && strings.ToLower(key) == key && !strings.Contains(key, "."):
		d.readField(key, text)
	default:
		d.readSentence(strings.TrimSpace(key + " " + text))
	}
}

// typeParens is a type written in parentheses, as "(bool, optional)", and typeBrackets one written
// in brackets, as "[int]".
var (
	typeParens   = regexp.MustCompile(`\(\s*([a-z][a-z0-9 _]*?)\s*(?:,\s*([a-z ,]+?)\s*)?\)`)
	typeBrackets = regexp.MustCompile(`(?i)\[(string|boolean|bool|integer|int|float|number|trigger|effect|date)\]`)
)

// defaultPhrase is a default written in a sentence, as "defaults to 0".
var defaultPhrase = regexp.MustCompile(`(?i)(?:^|[\s(\[,])default(?:s\s+to|\s+is|\s+value(?:\s+is)?|\s*[:=]|\s+)\s*["']?([A-Za-z0-9_.+-]+)`)

// defaultStops are the words that follow "default" in a sentence and are no default, as in "the
// default behavior".
var defaultStops = []string{"value", "values", "is", "to", "the", "a", "an", "by", "behavior", "option", "one"}

// resolveText reads the sentences about a field. A placeholder at their start is its value, and the
// rest is its hover text, which may also say its type, whether it is required, and its default.
func (d *docReader) resolveText(field *schema.Field, lines ...string) {
	text := strings.TrimSpace(strings.Join(lines, " "))
	if value, rest := splitValue(text); strings.HasPrefix(value, "<") {
		d.resolveValue(field, value)
		text = rest
	}

	if text == "" {
		return
	}

	description := strings.TrimSpace(field.Description.Value + " " + text)
	field.Description = schema.Fact[string]{Value: description, Source: schema.SourceDocFiles}
	if opening, ok := findDocType(text); ok {
		resolveDocType(field, opening, schema.SourceDocFiles)
	}

	if parens := typeParens.FindStringSubmatch(text); parens != nil {
		resolveType(field, parens[1]+","+parens[2])
	}

	if brackets := typeBrackets.FindStringSubmatch(text); brackets != nil {
		resolveDocType(field, brackets[1], schema.SourceDocFiles)
	}

	resolveRequired(field, text)
	if defaultMatch := defaultPhrase.FindStringSubmatch(text); defaultMatch != nil &&
		!slices.Contains(defaultStops, strings.ToLower(defaultMatch[1])) {
		resolveDefault(field, defaultMatch[1])
	}
}

// findDocType returns the type a sentence starts with, after any article, the longest that fits.
// It returns false where there is none, or where the type says neither what a block holds, nor yes
// or no, nor a database.
func findDocType(text string) (string, bool) {
	terms := strings.Fields(text)
	for position, term := range terms {
		terms[position] = strings.Trim(term, ".,:;()")
	}

	if len(terms) > 1 && slices.Contains([]string{"a", "an", "the"}, strings.ToLower(terms[0])) {
		terms = terms[1:]
	}

	for length := len(terms); length > 0; length-- {
		phrase := strings.Join(terms[:length], " ")
		if written, ok := lookupDocType(phrase); ok {
			return phrase, written.Shape != "" || written.ValueType == schema.ValueTypeBoolean || written.Database != ""
		}
	}

	return "", false
}

// requirementTerm is a term of a doc file that says whether a field must be written.
var requirementTerm = regexp.MustCompile(`(?i)\b(optional|required|mandatory)\b`)

// resolveType reads a type written in parentheses, as "(int, optional)", where optional, required
// and mandatory say whether the field must be written.
func resolveType(field *schema.Field, text string) {
	written, _, _ := strings.Cut(text, ",")
	resolveDocType(field, strings.Join(strings.Fields(requirementTerm.ReplaceAllString(written, "")), " "), schema.SourceDocFiles)
	for piece := range strings.SplitSeq(text, ",") {
		resolveRequired(field, piece)
	}
}

// resolveDocType gives a field what a type of the doc files means, from the given source. A type
// PMT does not know says nothing, and the field keeps why.
func resolveDocType(field *schema.Field, term string, source schema.Source) {
	written, ok := lookupDocType(term)
	if !ok && term != "" {
		field.Cause = cmp.Or(field.Cause, schema.CauseUnknownLine)
	}

	if written.Shape != "" {
		field.Shape.Resolve(written.Shape, source)
	}

	if written.ValueType != "" {
		expected := schema.Expected{ValueType: written.ValueType, Database: written.Database, Values: written.Values}
		field.Value.Resolve(expected, source)
	}
}

// conditionPhrase is how a sentence says a field is needed only in some cases, as "only used when"
// and "required if" do.
var conditionPhrase = regexp.MustCompile(`(?i)\b(?:only (?:used|needed|valid|applies|relevant) (?:when|if|for)|required (?:if|when)|ignored (?:if|when|unless)|needed (?:if|when))\b`)

// resolveRequired reads from a sentence whether a field is required, optional, or needed only in
// some cases. What was said first is kept.
func resolveRequired(field *schema.Field, text string) {
	term := strings.ToLower(requirementTerm.FindString(text))
	switch {
	case conditionPhrase.MatchString(text):
		field.Required.Resolve(schema.RequirementConditional, schema.SourceDocFiles)
	case term == "optional":
		field.Required.Resolve(schema.RequirementOptional, schema.SourceDocFiles)
	case term != "":
		field.Required.Resolve(schema.RequirementAlways, schema.SourceDocFiles)
	}
}

func resolveDefault(field *schema.Field, value string) {
	if value != "" {
		field.Default.Resolve(value, schema.SourceDocFiles)
	}
}

// alternatives is a value written as several joined by / or |, as yes/no is.
var alternatives = regexp.MustCompile(`^([A-Za-z0-9_.+-]+(?:[/|][A-Za-z0-9_.+-]+)+)$`)

// resolveValue reads a field's type from the value a doc file writes for it: a placeholder, a list
// such as a/b, or a sample value. What a placeholder writes in parentheses is passed over.
func (d *docReader) resolveValue(field *schema.Field, value string) {
	inner, isPlaceholder := strings.CutPrefix(value, "<")
	inner = strings.ToLower(strings.TrimSuffix(inner, ">"))
	if isPlaceholder {
		inner, _, _ = strings.Cut(inner, "(")
		inner = strings.TrimSpace(inner)
	}

	_, isType := lookupDocType(inner)
	_, isDate := jomini.ParseGameDate(value)
	stem, isKey := strings.CutSuffix(inner, "_key")
	database, _ := d.gameSchema.ResolveTypeDatabase(stem)

	// a placeholder that names a game's type, as <pop type>, names its definitions; a doc file
	// never means a GUI or graphics database by it
	isDrawn := strings.HasPrefix(database, schema.GUIDatabasePrefix) || strings.HasPrefix(database, "gfx/")
	namesDatabase := database != "" && !isType && (isKey || isPlaceholder && !isDrawn)
	switch {
	case value == "": // nothing is written

	case strings.HasPrefix(value, "{"):
		resolveDocType(field, "block", schema.SourceDocFiles)

	case alternatives.MatchString(inner):
		// types joined by a slash, as number/scripted, are no list of values, and say nothing
		alternative := strings.FieldsFunc(inner, func(r rune) bool { return r == '/' || r == '|' })
		if slices.ContainsFunc(alternative, func(term string) bool { _, ok := lookupDocType(term); return ok }) {
			field.Cause = cmp.Or(field.Cause, schema.CauseUnknownLine)
		} else {
			resolveChoices(field, alternative, schema.SourceDocFiles)
		}

	case namesDatabase:
		field.Value.Resolve(schema.Expected{ValueType: schema.ValueTypeReference, Database: database}, schema.SourceDocFiles)

	case isPlaceholder || isType:
		resolveDocType(field, inner, schema.SourceDocFiles)

	case jomini.Classify(value) == jomini.TokenNumber:
		resolveDocType(field, "number", schema.SourceDocFiles)

	case schema.IsBoolean(value):
		resolveDocType(field, "bool", schema.SourceDocFiles)

	case isDate:
		resolveDocType(field, "date", schema.SourceDocFiles)

	case strings.HasPrefix(value, `"`):
		resolveDocType(field, "string", schema.SourceDocFiles)
	}
}

// resolveChoices adds values to the list a field takes one of, in place of any other type the
// field was given. A value marked "(default" is also the default, and a list of only yes and no
// makes the field a yes or no.
func resolveChoices(field *schema.Field, values []string, source schema.Source) {
	var choices []string
	if field.Value.Value.ValueType == schema.ValueTypeChoice {
		choices = field.Value.Value.Choices
	}

	for _, value := range values {
		term := findTerm(value)
		if term == "" {
			continue
		}

		if strings.Contains(strings.ToLower(value), "(default") {
			resolveDefault(field, term)
		}

		if !slices.Contains(choices, term) {
			choices = append(choices, term)
		}
	}

	if len(choices) == 0 {
		return
	}

	expected := schema.Expected{ValueType: schema.ValueTypeChoice, Choices: choices}
	if slices.Equal(slices.Sorted(slices.Values(choices)), []string{schema.No, schema.Yes}) {
		expected = schema.Expected{ValueType: schema.ValueTypeBoolean}
	}

	field.Value = schema.Fact[schema.Expected]{Value: expected, Source: source}
}

// findTerm returns the first word of a text, without quotes, parentheses, commas or semicolons.
func findTerm(text string) string {
	terms := strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`"'(),;`, r) })
	if len(terms) == 0 {
		return ""
	}

	return terms[0]
}

// spreadDescriptions gives each field with no hover text the one the doc files write for a field
// of the same key elsewhere in its database.
func spreadDescriptions(gameSchema *schema.Schema) {
	for _, database := range gameSchema.Databases {
		descriptions := map[string]string{}
		schema.WalkField(database.Field, func(key string, field *schema.Field) {
			if field.Description.Source == schema.SourceDocFiles && descriptions[key] == "" {
				descriptions[key] = field.Description.Value
			}
		})
		schema.WalkField(database.Field, func(key string, field *schema.Field) {
			if description := descriptions[key]; description != "" && !field.Description.IsStated() {
				field.Description.Resolve(description, schema.SourceDocFiles)
			}
		})
	}
}
