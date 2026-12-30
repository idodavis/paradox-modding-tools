package schema

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

type labelList string

const (
	labelListNone   labelList = ""
	labelListEnum   labelList = "enum"
	labelListScopes labelList = "scopes"
	docDateKey                = "date"
)

var (
	docSource = facts.Source{Kind: facts.SourceDocs, Certainty: facts.CertaintyLikely}

	docMarkers = []string{
		"readme", "info", "example", "examples", "template", "help", "documentation",
	}

	requiredWordRegexp    = regexp.MustCompile(`(?i)\b(optional|required|mandatory)\b`)
	hashRunRegexp         = regexp.MustCompile(`^(?:#+\s*)+`)
	headingLineRegexp     = regexp.MustCompile(`^(=+ *[^=]* *=+|[-=#*_|]{3,}|[A-Z][A-Z0-9 _/:-]{2,}|-[a-z_]+(=<[^>]*>)?)$`)
	briefLineRegexp       = regexp.MustCompile(`(?i)^brief\s*[:=]?\s*([A-Za-z_][A-Za-z0-9_.]*)\s*(?:-[^(]*)?(?:\(\s*([^)]*)\))?`)
	statementLineRegexp   = regexp.MustCompile(`^(<[^>]+>(?:\.<[^>]+>)*|\$\w+\$|\w+:[\w@.]+|\w+(?:/\w+)+|[A-Za-z_@][A-Za-z0-9_.'-]*|\d[0-9.]*)\s*(?:\?=|==|<=|>=|=|<|>)\s*(.*)$`)
	braceLineRegexp       = regexp.MustCompile(`^[{}. ]+$`)
	labelLineRegexp       = regexp.MustCompile(`^([A-Z][A-Za-z ]{1,24}|format):\s*(.*)$`)
	fieldLineRegexp       = regexp.MustCompile(`^([a-z_][a-z0-9_]*):\s+(\S.*)$`)
	bulletLineRegexp      = regexp.MustCompile(`^[-*]\s+(.*)$`)
	bulletKeyRegexp       = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.]*)\s*(?:[:-]\s+(.*))?$`)
	enumLabelRegexp       = regexp.MustCompile(`(?i)^(?:possible|valid|available|allowed|supported) \w+$`)
	scopeLabelRegexp      = regexp.MustCompile(`(?i)^(?:supported |available )?scopes?$`)
	typeParensRegexp      = regexp.MustCompile(`\(\s*([a-z][a-z0-9 _]*?)\s*(?:,\s*([a-z ,]+?)\s*)?\)`)
	typeBracketsRegexp    = regexp.MustCompile(`(?i)\[(string|boolean|bool|integer|int|float|number|trigger|effect|date)\]`)
	defaultPhraseRegexp   = regexp.MustCompile(`(?i)(?:^|[\s(\[,])default(?:s\s+to|\s+is|\s+value(?:\s+is)?|\s*[:=]|\s+)\s*["']?([A-Za-z0-9_.+-]+)`)
	conditionPhraseRegexp = regexp.MustCompile(`(?i)\b(?:only (?:used|needed|valid|applies|relevant) (?:when|if|for)|required (?:if|when)|ignored (?:if|when|unless)|needed (?:if|when))\b`)
	slashWordsRegexp      = regexp.MustCompile(`^([A-Za-z0-9_.+-]+(?:[/|][A-Za-z0-9_.+-]+)+)$`)
	termTokenRegexp       = regexp.MustCompile(`^[A-Za-z0-9_.+-]+`)

	defaultStops = []string{
		"value", "values", "is", "to", "the", "a", "an", "by", "behavior", "option", "one",
	}

	docBoolSpec      = &lang.Spec{ValueKind: lang.ValueBool}
	docNumberSpec    = &lang.Spec{ValueKind: lang.ValueNumber, TakesScriptValues: true}
	docFormulaNum    = &lang.Spec{ValueKind: lang.ValueNumber, Shape: lang.ShapeFormula, TakesScriptValues: true}
	docDateSpec      = &lang.Spec{ValueKind: lang.ValueDate}
	docStringSpec    = &lang.Spec{ValueKind: lang.ValueString}
	docLocSpec       = &lang.Spec{ValueKind: lang.ValueReference, Database: lang.LocalizationDatabase}
	docDescSpec      = &lang.Spec{ValueKind: lang.ValueReference, Database: lang.LocalizationDatabase, Shape: lang.ShapeChoice}
	docFileSpec      = &lang.Spec{ValueKind: lang.ValueReference, Database: lang.FilesDatabase}
	docAnimSpec      = &lang.Spec{ValueKind: lang.ValueReference, Database: "portrait_animations"}
	docColorSpec     = &lang.Spec{ValueKind: lang.ValueColor}
	docTriggerSpec   = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeTriggers}
	docEffectSpec    = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeEffects}
	docModifierSpec  = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeModifiers}
	docWeightSpec    = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeWeight}
	docFormulaSpec   = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeFormula}
	docChoiceSpec    = &lang.Spec{ValueKind: lang.ValueBlock, Shape: lang.ShapeChoice}
	docOpenBlockSpec = &lang.Spec{ValueKind: lang.ValueBlock}

	docWordSpecs = map[string]*lang.Spec{
		"bool":                          docBoolSpec,
		"boolean":                       docBoolSpec,
		"yes no":                        docBoolSpec,
		"true false":                    docBoolSpec,
		"int":                           docNumberSpec,
		"int32":                         docNumberSpec,
		"uint32":                        docNumberSpec,
		"int64":                         docNumberSpec,
		"uint64":                        docNumberSpec,
		"integer":                       docNumberSpec,
		"float":                         docNumberSpec,
		"fixed point":                   docNumberSpec,
		"fixed":                         docNumberSpec,
		"number":                        docNumberSpec,
		"scripted value int32":          docNumberSpec,
		"scripted value fixed point":    docNumberSpec,
		"scripted value float":          docNumberSpec,
		"scripted value number":         docNumberSpec,
		"percent":                       docNumberSpec,
		"percentage":                    docNumberSpec,
		"value":                         docFormulaNum,
		"script value":                  docFormulaNum,
		"scripted value":                docFormulaNum,
		"date":                          docDateSpec,
		"string":                        docStringSpec,
		"text":                          docStringSpec,
		"name":                          docStringSpec,
		"tag":                           docStringSpec,
		"key":                           docStringSpec,
		"database key":                  docStringSpec,
		"id":                            docStringSpec,
		"localization":                  docLocSpec,
		"localization key":              docLocSpec,
		"loc key":                       docLocSpec,
		"loc":                           docLocSpec,
		"dynamic description":           docDescSpec,
		"dynamic desc":                  docDescSpec,
		"desc":                          docDescSpec,
		"file":                          docFileSpec,
		"path":                          docFileSpec,
		"texture":                       docFileSpec,
		"file path":                     docFileSpec,
		"string path":                   docFileSpec,
		"icon":                          docFileSpec,
		"dds":                           docFileSpec,
		"path to animation":             docAnimSpec,
		"color":                         docColorSpec,
		"jomini color":                  docColorSpec,
		"colour":                        docColorSpec,
		"rgb":                           docColorSpec,
		"hsv":                           docColorSpec,
		"trigger":                       docTriggerSpec,
		"triggers":                      docTriggerSpec,
		"scripted trigger":              docTriggerSpec,
		"condition":                     docTriggerSpec,
		"conditions":                    docTriggerSpec,
		"effect":                        docEffectSpec,
		"effects":                       docEffectSpec,
		"scripted effect":               docEffectSpec,
		"modifier":                      docModifierSpec,
		"modifiers":                     docModifierSpec,
		"modifier block":                docModifierSpec,
		"static modifier":               docModifierSpec,
		"scaled and triggered modifier": docModifierSpec,
		"mtth":                          docWeightSpec,
		"weight":                        docWeightSpec,
		"ai will do":                    docWeightSpec,
		"ai chance":                     docWeightSpec,
		"script value block":            docFormulaSpec,
		"dynamic description block":     docChoiceSpec,
		"block":                         docOpenBlockSpec,
		"cost":                          docOpenBlockSpec,
		"scripted cost":                 docOpenBlockSpec,
		"effect group":                  docOpenBlockSpec,
		"vector 2":                      docOpenBlockSpec,
		"vector 3":                      docOpenBlockSpec,
		"vec2":                          docOpenBlockSpec,
		"vec3":                          docOpenBlockSpec,
	}
)

type docFileReader struct {
	builder     *builder
	root        *lang.Spec
	blocks      []*lang.Spec
	current     *lang.Spec
	isHeader    bool
	header      string
	comments    []string
	list        labelList
	opening     []string
	hasFields   bool
	openingDone bool
	scriptLines int
	proseLines  int
}

func (b *builder) buildDocs(installPath string, listing []game.File) error {
	for _, file := range listing {
		dbName, isPartial, ok := b.findDocFileDatabase(file.StageRelativePath())
		db := b.Databases[dbName]
		if !ok || db == nil {
			continue
		}

		text, err := files.ReadText(file.Path)
		if err != nil {
			return err
		}

		fileKeyed := db.Facts.Key.Kind == facts.KeyFileName || db.Facts.Key.Kind == facts.KeyFileNameFrom
		reader, isDoc := b.parseDocFile(text.Text, file.RelativePath, fileKeyed)
		if !isDoc {
			continue
		}

		if isPartial {
			reader.opening = nil
		}

		readme, _ := files.ToRelativePath(installPath, file.Path)
		reader.applyToDatabase(db, readme)
		if !isPartial && db.Readme == "" {
			db.Readme = readme
		}
	}

	return nil
}

func (b *builder) findDocFileDatabase(rel string) (string, bool, bool) {
	base := strings.ToLower(path.Base(rel))
	stem := strings.TrimSuffix(base, path.Ext(base))
	terms := strings.FieldsFunc(stem, func(r rune) bool { return !unicode.IsLetter(r) })
	isMarked := slices.ContainsFunc(terms, func(term string) bool {
		return slices.Contains(docMarkers, term)
	})
	if path.Ext(base) != ".info" && path.Ext(base) != ".md" &&
		!strings.HasPrefix(base, "readme") && (path.Ext(base) != ".txt" || !isMarked) {
		return "", false, false
	}

	var folders []string
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		folders = append(folders, dir)
	}

	namedFolder := path.Dir(rel) + "/" + strings.TrimLeft(stem, "_")
	for pos, folder := range append(folders, namedFolder) {
		matches, top := lang.RankDatabases(b.Databases, folder, true)
		if top > 0 {
			return matches[0], pos > 0 && pos < len(folders), true
		}

		if len(matches) > 0 {
			return matches[0], pos > 0 && pos < len(folders), true
		}
	}

	return "", false, false
}

func (b *builder) parseDocFile(text, rel string, fileKeyed bool) (*docFileReader, bool) {
	reader := &docFileReader{
		builder: b,
		root:    &lang.Spec{Source: docSource},
	}
	if fileKeyed {
		reader.blocks = []*lang.Spec{reader.root}
	}

	isMarkdown := strings.EqualFold(path.Ext(rel), ".md")
	for raw := range strings.Lines(text) {
		reader.readLine(raw, isMarkdown && strings.HasPrefix(raw, "#"))
	}

	reader.closeHeader()
	isScript := strings.EqualFold(path.Ext(rel), ".txt") && reader.proseLines < reader.scriptLines
	if (reader.proseLines == 0 && !strings.Contains(text, "#")) || isScript {
		return nil, false
	}

	return reader, true
}

func (d *docFileReader) applyToDatabase(db *lang.Database, readme string) {
	if db.Field == nil {
		db.Field = &lang.Spec{}
	}

	if desc := strings.Join(d.opening, " "); desc != "" && db.Field.Description == "" {
		db.Field.Description = desc
		db.Readme = readme
	}

	switch db.Field.Shape {
	case lang.ShapeTriggers, lang.ShapeEffects, lang.ShapeFormula:
		return
	}

	shape := cmp.Or(db.Field.Shape, lang.ShapeFields)
	d.mergeDocFields(db.Field, d.root, shape)
}

func (d *docFileReader) mergeDocFields(dst, doc *lang.Spec, shape lang.Shape) {
	for key, child := range doc.Fields {
		target := dst.BuildChild(key, docSource)
		shallow := *child
		shallow.Fields = nil
		target.Merge(&shallow)
		if !d.holdsScript(shape, key, child) {
			d.mergeDocFields(target, child, lang.ShapeUnknown)
		}
	}
}

func (d *docFileReader) holdsScript(shape lang.Shape, key string, field *lang.Spec) bool {
	isBlock := len(field.Fields) > 0 || field.ValueKind == lang.ValueBlock
	parentRec := &lang.Record{Shape: shape}
	construct := d.builder.LookupConstruct(parentRec, key, isBlock)

	return field.Shape != "" || field.ValueKind == lang.ValueNumber ||
		(construct != nil && construct.Field != nil && construct.Field.Shape != "")
}

func (d *docFileReader) readLine(raw string, isHeading bool) {
	line := strings.TrimSpace(raw)
	text := strings.TrimSpace(hashRunRegexp.ReplaceAllString(line, ""))
	code, comment := splitDocComment(text)

	stmt := statementLineRegexp.FindStringSubmatch(code)
	if bullet := bulletLineRegexp.FindStringSubmatch(code); stmt == nil && bullet != nil {
		stmt = statementLineRegexp.FindStringSubmatch(bullet[1])
	}

	isStmt := stmt != nil && !strings.EqualFold(stmt[1], "root") && !isDocNote(stmt[1], stmt[2])
	opens := strings.Count(code, "{") - strings.Count(code, "}")
	d.countLine(line, isStmt || braceLineRegexp.MatchString(code))

	switch {
	case line == "":
		d.comments, d.list = nil, labelListNone
		d.openingDone = d.openingDone || len(d.opening) > 0

	case text == "":

	case strings.HasPrefix(line, "#") && briefLineRegexp.MatchString(text):
		brief := briefLineRegexp.FindStringSubmatch(text)
		d.closeHeader()
		field := &lang.Spec{Source: docSource}
		d.builder.applyTypePhrase(field, brief[2])
		d.current, d.isHeader, d.header = field, true, brief[1]
		d.comments, d.list = nil, labelListNone

	case isStmt:
		val, rest := splitDocValue(strings.TrimSpace(stmt[2]))
		d.readStatement(stmt[1], val, strings.TrimSpace(rest+" "+comment), opens)

	case braceLineRegexp.MatchString(code):
		d.readStatement("", "", "", opens)

	case isHeading || headingLineRegexp.MatchString(text):
		d.comments, d.list = nil, labelListNone

	case strings.HasPrefix(text, "scope:"):
		d.readProse(text)

	case labelLineRegexp.MatchString(text):
		label := labelLineRegexp.FindStringSubmatch(text)
		d.readLabel(label[1], label[2])

	case fieldLineRegexp.MatchString(text):
		fieldMatch := fieldLineRegexp.FindStringSubmatch(text)
		d.readField(fieldMatch[1], fieldMatch[2])
		d.comments = nil

	case bulletLineRegexp.MatchString(text):
		d.readBullet(bulletLineRegexp.FindStringSubmatch(text)[1])

	default:
		d.readProse(text)
	}
}

func splitDocComment(line string) (string, string) {
	isQuoted := false
	for i := range len(line) {
		switch line[i] {
		case '"':
			isQuoted = !isQuoted

		case '#':
			if !isQuoted {
				return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
			}
		}
	}

	return line, ""
}

func isDocNote(key, value string) bool {
	return strings.ContainsAny(key, ":/$") && !strings.HasPrefix(value, "{")
}

func (d *docFileReader) countLine(line string, isCode bool) {
	switch {
	case line == "":

	case isCode && !strings.HasPrefix(line, "#"):
		d.scriptLines++

	default:
		d.proseLines++
	}
}

func (d *docFileReader) closeHeader() {
	if d.header != "" {
		d.buildTopField(d.header).Merge(d.current)
		d.header = ""
	}
}

func (d *docFileReader) buildTopField(key string) *lang.Spec {
	d.hasFields = true

	return d.root.BuildChild(key, docSource)
}

func splitDocValue(value string) (string, string) {
	if strings.HasPrefix(value, "{") || strings.HasPrefix(value, `"`) {
		return value, ""
	}

	if strings.HasPrefix(value, "<") {
		if end := strings.Index(value, ">"); end > 0 {
			return value[:end+1], strings.TrimSpace(value[end+1:])
		}
	}

	first, rest, _ := strings.Cut(value, " ")

	return first, strings.TrimSpace(rest)
}

func (d *docFileReader) readStatement(key, value, text string, opens int) {
	d.hasFields = true
	holder := d.root
	if len(d.blocks) > 0 {
		holder = d.blocks[len(d.blocks)-1]
	}

	isEntry := len(d.blocks) == 0 && (opens > 0 || strings.HasPrefix(value, "{"))
	field := holder
	if key != "" && !isEntry && !isStandInKey(key) {
		step := key
		if jomini.Classify(step).IsNumberKey() || step == docDateKey {
			step = jomini.NumberKey
		}

		if d.header != key {
			d.closeHeader()
		}

		field = holder.BuildChild(step, docSource)
		if d.header == key {
			field.Merge(d.current)
			d.header = ""
		}

		d.resolveText(field, append(d.comments, text)...)
		d.resolveValue(field, value)
		d.current, d.list = field, labelListNone
	}

	for range max(opens, 0) {
		d.blocks = append(d.blocks, field)
	}

	d.blocks = d.blocks[:max(len(d.blocks)+min(opens, 0), 0)]
	d.comments, d.isHeader = nil, false
}

func isStandInKey(key string) bool {
	return strings.HasPrefix(key, "<") || strings.ContainsAny(key, ":/$")
}

func (d *docFileReader) readProse(text string) {
	if !d.hasFields && !d.openingDone {
		d.opening = append(d.opening, text)
	}

	if d.isHeader && d.current != nil {
		d.resolveText(d.current, text)

		return
	}

	d.comments = append(d.comments, text)
}

func (d *docFileReader) readLabel(title, text string) {
	label := strings.ToLower(title)
	switch {
	case d.current == nil:
		d.readProse(title + ": " + text)

	case label == "default":
		applyDefault(d.current, findDocTerm(text))

	case scopeLabelRegexp.MatchString(label):
		d.list = labelListScopes

	case enumLabelRegexp.MatchString(label):
		d.list = labelListEnum
		d.builder.applyEnumWords(d.current, strings.Split(text, ","), docSource)

	default:
		d.readProse(title + ": " + text)
	}
}

func (d *docFileReader) readField(key, text string) {
	field := d.buildTopField(key)
	d.resolveText(field, text)
	d.current, d.isHeader = field, false
}

func (d *docFileReader) readBullet(bullet string) {
	key, text := "", bullet
	if match := bulletKeyRegexp.FindStringSubmatch(bullet); match != nil {
		key, text = match[1], match[2]
	}

	switch {
	case d.list == labelListEnum && d.current != nil:
		d.builder.applyEnumWords(d.current, []string{cmp.Or(key, text)}, docSource)

	case d.list == labelListScopes && d.current != nil:

	case key != "" && text != "" && strings.ToLower(key) == key && !strings.Contains(key, "."):
		d.readField(key, text)

	default:
		d.readProse(strings.TrimSpace(key + " " + text))
	}
}

func (d *docFileReader) resolveText(field *lang.Spec, lines ...string) {
	text := strings.TrimSpace(strings.Join(lines, " "))
	if val, rest := splitDocValue(text); strings.HasPrefix(val, "<") {
		d.resolveValue(field, val)
		text = rest
	}

	if text == "" {
		return
	}

	field.Description = strings.TrimSpace(field.Description + " " + text)
	if opening, ok := d.builder.findLeadingDocType(text); ok {
		d.builder.applyDocType(field, opening, docSource)
	}

	if parens := typeParensRegexp.FindStringSubmatch(text); parens != nil {
		d.builder.applyTypePhrase(field, parens[1]+","+parens[2])
	}

	if brackets := typeBracketsRegexp.FindStringSubmatch(text); brackets != nil {
		d.builder.applyDocType(field, brackets[1], docSource)
	}

	applyRequired(field, text)
	if match := defaultPhraseRegexp.FindStringSubmatch(text); match != nil &&
		!slices.Contains(defaultStops, strings.ToLower(match[1])) {
		applyDefault(field, match[1])
	}
}

func (b *builder) findLeadingDocType(text string) (string, bool) {
	words := strings.Fields(text)
	for pos, word := range words {
		words[pos] = strings.Trim(word, ".,:;()")
	}

	if len(words) > 1 && slices.Contains([]string{"a", "an", "the"}, strings.ToLower(words[0])) {
		words = words[1:]
	}

	for length := len(words); length > 0; length-- {
		phrase := strings.Join(words[:length], " ")
		if spec := docWordSpecs[lang.ToPhrase(phrase)]; spec != nil {
			return phrase, spec.Shape != "" || spec.ValueKind == lang.ValueBool || spec.Database != ""
		}
	}

	return "", false
}

func (b *builder) applyTypePhrase(field *lang.Spec, text string) {
	kind, _, _ := strings.Cut(text, ",")
	cleaned := strings.Join(strings.Fields(requiredWordRegexp.ReplaceAllString(kind, "")), " ")
	b.applyDocType(field, cleaned, docSource)
	for part := range strings.SplitSeq(text, ",") {
		applyRequired(field, part)
	}
}

func (b *builder) applyDocType(field *lang.Spec, term string, src facts.Source) {
	spec := docWordSpecs[lang.ToPhrase(term)]
	if spec == nil {
		return
	}

	cloned := spec.Clone()
	cloned.StampSource(src)
	if cloned.ValueKind == lang.ValueNumber && (cloned.Shape == lang.ShapeFormula || strings.Contains(lang.ToPhrase(term), "script")) {
		cloned.TakesScriptValues = true
	}

	if !field.HasValue() || src.Outranks(field.Source) {
		field.Merge(cloned)
	} else {
		if field.Shape == "" && cloned.Shape != "" {
			field.Shape = cloned.Shape
		}

		field.TakesScriptValues = field.TakesScriptValues || cloned.TakesScriptValues
	}
}

func applyRequired(field *lang.Spec, text string) {
	if field.Required != "" {
		return
	}

	term := strings.ToLower(requiredWordRegexp.FindString(text))
	switch {
	case conditionPhraseRegexp.MatchString(text):
		field.Required = lang.RequirementConditional
	case term == "optional":
		field.Required = lang.RequirementOptional
	case term != "":
		field.Required = lang.RequirementAlways
	}
}

func applyDefault(field *lang.Spec, value string) {
	if value != "" && field.Default == "" {
		field.Default = value
	}
}

func (d *docFileReader) resolveValue(field *lang.Spec, value string) {
	inner, isPlaceholder := strings.CutPrefix(value, "<")
	inner = strings.ToLower(strings.TrimSuffix(inner, ">"))
	if isPlaceholder {
		inner, _, _ = strings.Cut(inner, "(")
		inner = strings.TrimSpace(inner)
	}

	isType := docWordSpecs[lang.ToPhrase(inner)] != nil
	_, isDate := jomini.ParseDate(value)
	stem, isKey := strings.CutSuffix(inner, "_key")
	database, hasDatabase := d.builder.ResolveTypeDatabase(stem)
	isDrawn := strings.HasPrefix(database, "gui_") || strings.HasPrefix(database, "gfx/")
	namesDatabase := hasDatabase && !isType && (isKey || (isPlaceholder && !isDrawn))

	switch {
	case value == "":

	case strings.HasPrefix(value, "{"):
		d.builder.applyDocType(field, "block", docSource)

	case slashWordsRegexp.MatchString(inner):
		parts := strings.FieldsFunc(inner, func(r rune) bool { return r == '/' || r == '|' })
		hasType := slices.ContainsFunc(parts, func(part string) bool {
			return docWordSpecs[lang.ToPhrase(part)] != nil
		})
		if !hasType {
			d.builder.applyEnumWords(field, parts, docSource)
		}

	case namesDatabase:
		if !field.HasValue() {
			field.ValueKind = lang.ValueReference
			field.Database = database
		}

	case isPlaceholder || isType:
		d.builder.applyDocType(field, inner, docSource)

	case jomini.Classify(value) == jomini.ClassNumber:
		d.builder.applyDocType(field, "number", docSource)

	case slices.Contains(lang.Bools, value):
		d.builder.applyDocType(field, "bool", docSource)

	case isDate:
		d.builder.applyDocType(field, "date", docSource)

	case strings.HasPrefix(value, `"`):
		d.builder.applyDocType(field, "string", docSource)
	}
}

func (b *builder) applyEnumWords(field *lang.Spec, values []string, src facts.Source) {
	var words []string
	if field.ValueKind == lang.ValueEnum {
		words = slices.Clone(field.Enum)
	}

	for _, value := range values {
		term := findDocTerm(value)
		if term == "" {
			continue
		}

		if strings.Contains(strings.ToLower(value), "(default") {
			applyDefault(field, term)
		}

		if !slices.Contains(words, term) {
			words = append(words, term)
		}
	}

	if len(words) == 0 {
		return
	}

	if slices.Equal(slices.Sorted(slices.Values(words)), slices.Sorted(slices.Values(lang.Bools))) {
		field.ValueKind = lang.ValueBool
		field.Enum = nil
	} else {
		field.ValueKind = lang.ValueEnum
		field.Enum = words
	}

	if src.Outranks(field.Source) || field.Source.Kind == 0 {
		field.Source = src
	}
}

func findDocTerm(text string) string {
	trimmed := strings.TrimLeft(strings.TrimSpace(text), `"'`)

	return termTokenRegexp.FindString(trimmed)
}

func (b *builder) fillDocDescriptions() {
	for _, db := range b.Databases {
		if db.Field == nil {
			continue
		}

		byKey := make(map[string]string)
		lang.WalkSpec(db.Field, func(key string, child *lang.Spec) {
			if child.Description != "" && byKey[key] == "" {
				byKey[key] = child.Description
			}
		})

		lang.WalkSpec(db.Field, func(key string, child *lang.Spec) {
			if child.Description == "" && byKey[key] != "" {
				child.Description = byKey[key]
			}
		})
	}
}
