package schema

import (
	"cmp"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// The doc files are what a game ships beside its script to describe a database, as CK3's
// _traits.info. A doc file's sentences are no script a parser could read, so it is read a line at a
// time, by how each line is written.

// docValues holds what each type the doc files of the three games write says a key is given, by the
// type in lower-case words.
var docValues = map[string]string{
	"bool":    ValueBoolean,
	"boolean": ValueBoolean,
	"yes/no":  ValueBoolean,

	"int":                  ValueNumber,
	"integer":              ValueNumber,
	"int32":                ValueNumber,
	"number":               ValueNumber,
	"float":                ValueNumber,
	"decimal":              ValueNumber,
	"fixed point":          ValueNumber,
	"value":                ValueNumber,
	"script value":         ValueNumber,
	"scripted value":       ValueNumber,
	"scripted value int32": ValueNumber,

	"date": ValueDate,

	"string":     ValueText,
	"text":       ValueText,
	"name":       ValueText,
	"identifier": ValueText,

	"localization key":    ValueLocalization,
	"loc key":             ValueLocalization,
	"localisation key":    ValueLocalization,
	"dynamic description": ValueLocalization,

	"database key":           ValueKey,
	"key":                    ValueKey,
	"array of database keys": ValueKey,

	"string path": ValueFile,
	"path":        ValueFile,
	"texture":     ValueFile,
	"file":        ValueFile,

	"color": ValueColor,

	"trigger":  ValueTriggers,
	"triggers": ValueTriggers,
	"effect":   ValueEffects,
	"effects":  ValueEffects,

	"modifier":                      ValueModifiers,
	"modifiers":                     ValueModifiers,
	"modifier(s)":                   ValueModifiers,
	"scaled and triggered modifier": ValueModifiers,

	// A block, of which the type says nothing of what it holds.
	"block":         "",
	"mtth":          "",
	"scripted cost": "",
	"cost":          "",
	"vector 2":      "",
	"vector2":       "",

	// the doc files write it above a block of triggers, so it is no effect
	"effect group": "",

	// the doc files say a path, but the files write an animation's key
	"path to animation": "portrait_animations",
}

// lookupDocValue returns what a type a doc file writes says a key is given, in any casing, as
// LocalizationKey or localization_key. It returns false for a type PMT does not know.
func lookupDocValue(term string) (string, bool) {
	var words strings.Builder
	var previous rune
	for _, r := range term {
		if unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			words.WriteByte(' ')
		}

		if r == '_' {
			r = ' '
		}

		words.WriteRune(unicode.ToLower(r))
		previous = r
	}

	value, ok := docValues[words.String()]

	return value, ok
}

// scriptValues are the values of a key whose block holds script and no fields of its own.
var scriptValues = []string{ValueTriggers, ValueEffects, ValueModifiers, ValueNumber}

// readDocFiles reads each doc file among the game's files into the database it describes. What the
// dumps, PMT's facts and an earlier doc file say stands over what a later one says. A doc file in
// a folder below its database's describes only part of it, so its opening sentences do not become
// the database's description. A doc file that cannot be read is passed over.
func readDocFiles(gameSchema *Schema, list []files.File) {
	named := listNamedDatabases(gameSchema)
	for _, file := range list {
		database, isPartial, ok := findDocDatabase(gameSchema, file.PathBelowStage())
		if !ok {
			continue
		}

		text, err := files.ReadText(file.Path)
		if err != nil {
			continue
		}

		reader, ok := parseDocFile(named, text.Text, file.RelativePath)
		if !ok {
			continue
		}

		read := reader.root
		if !isPartial {
			read.Description = strings.Join(reader.description, " ")
		}

		read.Key = database.Key
		read.merge(&database.Field)
		removeExamples(read)
		database.Field = *read
	}

	spreadDescriptions(gameSchema)
}

// docFileTerms are the terms that make a .txt file a doc file where its name holds one.
var docFileTerms = []string{"readme", "info", "example", "examples", "template", "help", "documentation"}

// findDocDatabase returns the database a doc file describes: that of its folder, else of a folder
// above, else of the folder named as the file is. isPartial is set for a doc file below its
// database's folder, which describes only part of it. It returns false for a file that is no doc
// file, and where no database fits.
func findDocDatabase(gameSchema *Schema, relativePath string) (database *Database, isPartial, ok bool) {
	base := strings.ToLower(path.Base(relativePath))
	stem, extension := strings.TrimSuffix(base, path.Ext(base)), path.Ext(base)
	terms := strings.FieldsFunc(stem, func(r rune) bool { return !unicode.IsLetter(r) })
	isNamed := slices.ContainsFunc(terms, func(term string) bool { return slices.Contains(docFileTerms, term) })
	if extension != ".info" && extension != ".md" && !strings.HasPrefix(base, "readme") && (extension != ".txt" || !isNamed) {
		return nil, false, false
	}

	var above []string
	for folder := path.Dir(relativePath); folder != "."; folder = path.Dir(folder) {
		above = append(above, folder)
	}

	// the doc file's own folder, each folder above it, then the folder named as the file is
	for position, folder := range append(above, path.Dir(relativePath)+"/"+strings.TrimLeft(stem, "_")) {
		if database := gameSchema.findFolderDatabase(folder); database != nil {
			return database, position > 0 && position < len(above), true
		}
	}

	return nil, false, false
}

// removeExamples takes away each field a doc file writes in a block that holds script, at any
// depth: the keys there are an example of script. It takes the same from the field itself.
func removeExamples(field *Field) {
	if slices.Contains(scriptValues, field.Value) {
		maps.DeleteFunc(field.Fields, func(_ string, child *Field) bool { return child.Source == SourceDocFile })
	}

	for _, child := range field.Fields {
		removeExamples(child)
	}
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
	named map[string][]*Database // as listNamedDatabases gives them

	// root holds the fields the doc file writes at its top, and blocks the field of each block open
	// at the line being read.
	root   *Field
	blocks []*Field

	// current is the field the next sentences describe, nil before the first field.
	current *Field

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
func parseDocFile(named map[string][]*Database, text, relativePath string) (*docReader, bool) {
	reader := &docReader{named: named, root: &Field{Source: SourceDocFile}}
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

	isStatement := statement != nil && !strings.EqualFold(statement[1], "root") && !isSentence(statement[1], statement[2])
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
	return strings.ContainsAny(key, ":$") && !strings.HasPrefix(value, "{")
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
	field := &Field{Source: SourceDocFile}
	resolveType(field, brief[2])
	d.current, d.isHeader, d.header, d.comments, d.list = field, true, brief[1], nil, 0
}

// closeHeader gives what the last header said to the field of its key, where no statement of that
// key followed it.
func (d *docReader) closeHeader() {
	if d.header != "" {
		takeHeader(d.buildTopField(d.header), d.current)
		d.header = ""
	}
}

// takeHeader gives a field what a header said of its key, where the field does not say it itself.
func takeHeader(field, header *Field) {
	header.Key = field.Key
	header.merge(field)
	*field = *header
}

// buildTopField returns the doc file's field of a key at its top, adding it where the doc file has
// not written it yet, and notes that the fields have begun.
func (d *docReader) buildTopField(key string) *Field {
	d.hasFields = true

	return buildField(&d.root.Fields, key, SourceDocFile)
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

// readStatement reads a line of script as a field of its block, described by the sentences before
// it. opens is how many more blocks the line opens than it closes. A block opened at the doc
// file's top is the definition itself and makes no field, and nor does a placeholder. A key written
// as several between slashes, as days/months/years, is each.
func (d *docReader) readStatement(key, value, text string, opens int) {
	d.hasFields = true
	holder := d.root
	if len(d.blocks) > 0 {
		holder = d.blocks[len(d.blocks)-1]
	}

	isBlock := opens > 0 || strings.HasPrefix(value, "{")
	isDefinition := len(d.blocks) == 0 && isBlock
	field := holder
	if key != "" && !isDefinition && !isPlaceholderKey(key, isBlock) {
		for childKey := range strings.SplitSeq(key, "/") {
			field = d.readKey(holder, childKey)
			d.resolveText(field, append(d.comments, text)...)
			d.resolveValue(field, value)
			d.current, d.list = field, 0
		}
	}

	for range max(opens, 0) {
		d.blocks = append(d.blocks, field)
	}

	d.blocks = d.blocks[:max(len(d.blocks)+min(opens, 0), 0)]
	d.comments, d.isHeader = nil, false
}

// isPlaceholderKey reports whether a key stands for keys, as <key>, scope:actor and $target$ do,
// and as random/every/any_holder does before a block, where only its last part is written whole.
func isPlaceholderKey(key string, isBlock bool) bool {
	return strings.HasPrefix(key, "<") || strings.ContainsAny(key, ":$") || isBlock && strings.Contains(key, "/")
}

// readKey returns the field of a key in the field that holds it, with what the last header said
// of the key. A key written as a number or a date, and the key date the doc files write for one,
// are the one field of every such key.
func (d *docReader) readKey(holder *Field, key string) *Field {
	if d.header != key {
		d.closeHeader()
	}

	fieldKey := key
	if jomini.Classify(key).IsNumberKey() || key == "date" {
		fieldKey = jomini.NumberKey
	}

	field := buildField(&holder.Fields, fieldKey, SourceDocFile)
	if d.header == key {
		takeHeader(field, d.current)
		d.header = ""
	}

	return field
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

// readColonLine reads a "Title: text" line about the current field: a heading of a list of scopes
// or of values. Any other is read as a sentence.
func (d *docReader) readColonLine(head, text string) {
	heading := strings.ToLower(head)
	switch {
	case d.current != nil && scopeHeading.MatchString(heading):
		d.list = docListScopes

	case d.current != nil && choiceHeading.MatchString(heading):
		d.list = docListChoices
		resolveChoices(d.current, strings.Split(text, ","))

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
		resolveChoices(d.current, []string{cmp.Or(key, text)})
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

// resolveText reads the sentences about a field. A placeholder at their start is its value, and the
// rest is its description, which may also say its type and whether it is required.
func (d *docReader) resolveText(field *Field, lines ...string) {
	text := strings.TrimSpace(strings.Join(lines, " "))
	if value, rest := splitValue(text); strings.HasPrefix(value, "<") {
		d.resolveValue(field, value)
		text = rest
	}

	if text == "" {
		return
	}

	field.Description = strings.TrimSpace(field.Description + " " + text)
	if opening, ok := findDocType(text); ok {
		resolveDocType(field, opening)
	}

	if parens := typeParens.FindStringSubmatch(text); parens != nil {
		resolveType(field, parens[1]+","+parens[2])
	}

	if brackets := typeBrackets.FindStringSubmatch(text); brackets != nil {
		resolveDocType(field, brackets[1])
	}

	resolveRequired(field, text)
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
		opening := strings.Join(terms[:length], " ")
		if value, ok := lookupDocValue(opening); ok {
			return opening, !slices.Contains([]string{ValueNumber, ValueDate, ValueText, ValueColor, ValueKey}, value)
		}
	}

	return "", false
}

// requirementTerm is a term of a doc file that says whether a field must be written.
var requirementTerm = regexp.MustCompile(`(?i)\b(optional|required|mandatory)\b`)

// resolveType reads a type written in parentheses, as "(int, optional)", where optional, required
// and mandatory say whether the field must be written.
func resolveType(field *Field, text string) {
	written, _, _ := strings.Cut(text, ",")
	resolveDocType(field, strings.Join(strings.Fields(requirementTerm.ReplaceAllString(written, "")), " "))
	for piece := range strings.SplitSeq(text, ",") {
		resolveRequired(field, piece)
	}
}

// resolveDocType gives a field what a type of the doc files says its key is given. A type PMT does
// not know says nothing.
func resolveDocType(field *Field, term string) {
	if value, ok := lookupDocValue(term); ok {
		field.resolveValue(value, SourceDocFile)
	}
}

// conditionPhrase is how a sentence says a field is needed only in some cases, as "only used when"
// and "required if" do.
var conditionPhrase = regexp.MustCompile(`(?i)\b(?:only (?:used|needed|valid|applies|relevant) (?:when|if|for)|required (?:if|when)|ignored (?:if|when|unless)|needed (?:if|when))\b`)

// requiredOpening is how a sentence, or a piece of a type, says a field must be written: as its
// first word. The word further on says something else, as in "points required for construction".
var requiredOpening = regexp.MustCompile(`(?i)^\s*(required|mandatory)\b`)

// resolveRequired reads from a sentence whether a field must be written. One needed only in some
// cases is not required.
func resolveRequired(field *Field, text string) {
	if requiredOpening.MatchString(text) && !conditionPhrase.MatchString(text) {
		field.Required = true
	}
}

// alternatives is a value written as several joined by / or |, as yes/no is.
var alternatives = regexp.MustCompile(`^([A-Za-z0-9_.+-]+(?:[/|][A-Za-z0-9_.+-]+)+)$`)

// resolveValue reads what a field is given from the value a doc file writes for it: a placeholder,
// a list such as a/b, or a sample value. What a placeholder writes in parentheses is passed over.
// A placeholder that names a database, as <pop type> and <character id>, names its definitions; a
// doc file never means a GUI or graphics database by it.
func (d *docReader) resolveValue(field *Field, value string) {
	inner, isPlaceholder := strings.CutPrefix(value, "<")
	inner = strings.ToLower(strings.TrimSuffix(inner, ">"))
	if isPlaceholder {
		inner, _, _ = strings.Cut(inner, "(")
		inner = strings.TrimSpace(inner)
	}

	_, isType := lookupDocValue(inner)
	_, isDate := jomini.ParseGameDate(value)
	stem, isKey := strings.CutSuffix(strings.ReplaceAll(inner, " ", "_"), "_key")
	if isPlaceholder {
		stem = strings.TrimSuffix(stem, "_id")
	}

	database, isShared := findNamedDatabase(d.named, stem)
	isDrawn := database != nil && (strings.HasPrefix(database.Folder, "gui") || strings.HasPrefix(database.Folder, "gfx/"))
	namesDatabase := database != nil && !isShared && !isType && (isKey || isPlaceholder && !isDrawn)
	switch {
	case value == "" || strings.HasPrefix(value, "{"):
		// nothing is written, or a block, which says nothing of what it holds

	case alternatives.MatchString(inner):
		// types joined by a slash, as number/scripted, are no list of values, and say nothing
		alternative := strings.FieldsFunc(inner, func(r rune) bool { return r == '/' || r == '|' })
		if !slices.ContainsFunc(alternative, func(term string) bool { _, ok := lookupDocValue(term); return ok }) {
			resolveChoices(field, alternative)
		}

	case namesDatabase:
		field.resolveValue(database.Key, SourceDocFile)

	case isPlaceholder || isType:
		resolveDocType(field, inner)

	case jomini.Classify(value) == jomini.TokenNumber:
		resolveDocType(field, "number")

	case IsBoolean(value):
		resolveDocType(field, "bool")

	case isDate:
		resolveDocType(field, "date")

	case strings.HasPrefix(value, `"`):
		resolveDocType(field, "string")
	}
}

// resolveChoices adds words to the list a field takes one of, in place of what the field was said
// to be given. A list of only yes and no makes the field a yes or no.
func resolveChoices(field *Field, values []string) {
	for _, value := range values {
		terms := strings.FieldsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`"'(),;`, r) })
		if len(terms) > 0 && !slices.Contains(field.Choices, terms[0]) {
			field.Choices = append(field.Choices, terms[0])
		}
	}

	switch {
	case len(field.Choices) == 0:
	case slices.Equal(slices.Sorted(slices.Values(field.Choices)), []string{"no", "yes"}):
		field.Value, field.Choices = ValueBoolean, nil
	default:
		field.Value = ""
	}
}

// spreadDescriptions gives each field with no description the one the doc files write for a field
// of the same key elsewhere in its database.
func spreadDescriptions(gameSchema *Schema) {
	for _, database := range gameSchema.Databases {
		descriptions := map[string]string{}
		walkFields(database.Fields, func(field *Field) {
			if field.Source == SourceDocFile && descriptions[field.Key] == "" {
				descriptions[field.Key] = field.Description
			}
		})
		walkFields(database.Fields, func(field *Field) {
			field.Description = cmp.Or(field.Description, descriptions[field.Key])
		})
	}
}

// walkFields calls a function for each field of a map, and for each field inside one in turn, in
// the order of their keys.
func walkFields(fields map[string]*Field, visit func(field *Field)) {
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		field := fields[key]
		visit(field)
		walkFields(field.Fields, visit)
	}
}
