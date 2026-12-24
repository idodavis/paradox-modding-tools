package loadorder

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// NewDefinitionOptions say which definition BuildDefinition writes. What is left empty takes what
// PMT offers.
type NewDefinitionOptions struct {
	Database string `json:"database"`
	Origin   string `json:"origin"`

	// Name is the title a player reads of it, which its key is made from.
	Name string `json:"name"`

	// Texts are its other texts, each by the key of the field it is of.
	Texts map[string]string `json:"texts"`

	// Fields are the keys of the fields it starts with, and nil for those that have to be set or
	// that every definition of the game's writes.
	Fields []string `json:"fields"`

	// Values are what it starts fields with, in place of what the game's definitions write there
	// most, each by the keys that lead to its field from its own block: picture/reference.
	Values map[string]string `json:"values"`

	// Path is the script file it is added to.
	Path string `json:"path"`
}

// A NewDefinition is a definition as BuildDefinition writes it, with what its database lets it
// start with.
type NewDefinition struct {
	Key string `json:"key"`

	// Texts are the texts a player reads of it, its title first.
	Texts []NewText `json:"texts"`

	// Fields are the fields of its own block: those it starts with, then the others, the most
	// written first. GameCount is how many definitions of its database the game has.
	Fields    []NewField `json:"fields"`
	GameCount int        `json:"gameCount"`

	// Path is the script file it is added to, and Lines what is added there, with no indentation.
	// LocalizationPath is the file its texts are added to.
	Path             string   `json:"path"`
	Lines            []string `json:"lines"`
	LocalizationPath string   `json:"localizationPath"`

	// Pictures are its fields that name a picture or an icon, in the order of its Fields.
	Pictures []NewPicture `json:"pictures"`

	// Refusal says why it cannot be written as it is, and is "" where Fix is the edit that
	// writes it.
	Refusal string `json:"refusal"`
	Fix     Fix    `json:"fix"`
}

// A NewText is one text a new definition shows.
type NewText struct {
	// Field is the key of the field that names the text's localization key, and Label what the
	// text is called.
	Field string `json:"field"`
	Label string `json:"label"`

	// Key is its localization key. IsWritten is whether the definition names it by the field,
	// since the game does not work the key out from the definition's own.
	Key       string `json:"key"`
	IsWritten bool   `json:"isWritten"`

	Text string `json:"text"`
}

// A NewPicture is a field of a new definition that names a picture or an icon.
type NewPicture struct {
	// Field is the field, as the options' Values name one, and Texture the path on disk of the
	// picture the definition starts with there, "" where it names none.
	Field   string `json:"field"`
	Texture string `json:"texture"`

	// Textures are the pictures the game's definitions name there, the most written first.
	Textures []NewTexture `json:"textures"`
}

// A NewTexture is a texture a new definition may start with: the value that names it in script,
// and its path on disk.
type NewTexture struct {
	Value string `json:"value"`
	Path  string `json:"path"`
}

// A NewField is a field a new definition may start with. Its MostWritten is what the options'
// Values give the field, where they give it one.
type NewField struct {
	WrittenField

	// Field is what the schema says of the field, and nil where no source says.
	Field *schema.Field `json:"field,omitempty"`

	// IsTicked is whether the definition starts with it, by the options' Fields.
	IsTicked bool `json:"isTicked"`
}

// A WrittenField is how some definitions of a database write one field.
type WrittenField struct {
	Key string `json:"key"`

	// Count is how many of them write the field.
	Count int `json:"count"`

	// MostWritten is the plain value most of them give it, with schema.KeyPlace where the
	// definition's own key begins it, and "" where most write a block.
	MostWritten string `json:"mostWritten"`

	// Fields are the fields of its block as they write them, the most written first, where the
	// block holds no script.
	Fields []WrittenField `json:"fields"`
}

// A fieldCount counts the blocks that write a field, by the value each gives it, with the fields of
// its own blocks.
type fieldCount struct {
	count int

	// values count each value with schema.KeyPlace for the definition's key where the key begins
	// it, and asWritten each value as it is written.
	values    map[string]int
	asWritten map[string]int

	fields map[string]*fieldCount
}

// add counts the records of one block of a definition, each key once.
func (f *fieldCount) add(records []document.Record, definitionKey string) {
	for position, record := range records {
		isRepeated := slices.ContainsFunc(records[:position], func(above document.Record) bool {
			return above.Key == record.Key
		})
		if record.Key == "" || isRepeated {
			continue
		}

		if f.fields == nil {
			f.fields = map[string]*fieldCount{}
		}

		field := f.fields[record.Key]
		if field == nil {
			field = &fieldCount{values: map[string]int{}, asWritten: map[string]int{}}
			f.fields[record.Key] = field
		}

		value := record.Value
		if rest, ok := strings.CutPrefix(value, definitionKey); ok && value != "" {
			value = schema.KeyPlace + rest
		}

		field.count++
		field.values[value]++
		field.asWritten[record.Value]++
		if record.Value == "" && (record.Shape == "" || record.Shape == schema.ValueFields) {
			field.add(record.Records, definitionKey)
		}
	}
}

// list returns the fields counted, the most written first.
func (f *fieldCount) list() []WrittenField {
	written := make([]WrittenField, 0, len(f.fields))
	for key, field := range f.fields {
		mostWritten := ""
		for value, count := range field.values {
			if most := field.values[mostWritten]; count > most || count == most && value < mostWritten {
				mostWritten = value
			}
		}

		written = append(written, WrittenField{
			Key: key, Count: field.count, MostWritten: mostWritten, Fields: field.list(),
		})
	}

	slices.SortFunc(written, func(field, other WrittenField) int {
		return cmp.Or(cmp.Compare(other.Count, field.Count), cmp.Compare(field.Key, other.Key))
	})

	return written
}

// BuildDefinition returns a new definition of a database in a mod of the user's own, as the
// options have it: the least its database asks for, at the end of the mod's file of that database,
// which is made where there is none, with its texts in the mod's localization file of the first
// language. A field it starts with is given what the game's definitions write there most. It
// returns an error where the load order has no such database or mod.
func (l *LoadOrder) BuildDefinition(options NewDefinitionOptions) (NewDefinition, error) {
	database, ok := l.lookupDatabase(options.Database)
	root := l.findRoot(options.Origin)
	if !ok || root < 0 || !l.isOwnMod(options.Origin) {
		return NewDefinition{}, fmt.Errorf(
			"the load order has no database %q, or no mod %q to write to", options.Database, options.Origin,
		)
	}

	modRoot := l.Mounts.Roots[root]
	uses := l.findFieldUses(database)
	written := uses.counted.list()

	made := NewDefinition{Key: l.makeNewKey(database, modRoot, options.Name), GameCount: uses.count}
	made.Texts = l.listNewTexts(database, uses, written, made.Key)
	for position := range made.Texts {
		made.Texts[position].Text = strings.TrimSpace(options.Texts[made.Texts[position].Field])
	}
	made.Texts[0].Text = strings.TrimSpace(options.Name)
	made.Fields = listNewFields(database, written, made, options)
	made.Pictures = l.listNewPictures(database, uses.counted, made)
	made.Lines = writeNewLines(made, database)

	folder := uses.folder
	localizationPath := install.ToLocalizationPath(l.Game, nameFromFolder(modRoot), l.Languages[0])
	made.LocalizationPath = files.Join(modRoot.Folder, localizationPath)
	made.Path = options.Path
	if made.Path == "" && folder != "" {
		made.Path = l.buildNewPath(files.Join(modRoot.Folder, folder), l.hasOtherFileAt)
	}

	target, isInMod := files.ToFile(modRoot, made.Path)
	_, isDefined := l.Lookup(database.Key, made.Key, "")
	switch {
	case folder == "":
		made.Refusal = fmt.Sprintf("The game has no %s to start from.", database.Label)
	case made.Key == "":
		made.Refusal = "Give it a name."
	case isDefined:
		made.Refusal = fmt.Sprintf("The %s %s exists already.", database.SingularLabel, made.Key)
	case !isInMod:
		made.Refusal = fmt.Sprintf("%s is not in %s.", filepath.Base(made.Path), l.DescribeOrigin(options.Origin))
	}
	if made.Refusal != "" {
		return made, nil
	}

	var err error
	made.Fix, err = l.buildNewFix(database, modRoot, target, localizationPath, made)

	return made, err
}

// keptFieldUses are the field uses BuildDefinition has read, by the key of their database.
type keptFieldUses struct {
	mu         sync.Mutex
	byDatabase map[string]*fieldUses // guarded by mu
}

// fieldUses are what BuildDefinition reads of the game's own definitions of a database: how many
// there are, how many have a title and a description, the folder of the first, and how they write
// the fields of their own blocks.
type fieldUses struct {
	count, titled, described int
	folder                   string
	counted                  fieldCount
}

// findFieldUses returns the field uses of a database, read the first time they are asked for in the
// load order, since the game's files of the database are walked for them.
func (l *LoadOrder) findFieldUses(database *schema.Database) *fieldUses {
	l.fieldUses.mu.Lock()
	defer l.fieldUses.mu.Unlock()

	if uses, ok := l.fieldUses.byDatabase[database.Key]; ok {
		return uses
	}

	game := l.List(database.Key, files.OriginVanilla)
	l.FillRecords(game)
	uses := &fieldUses{count: len(game), folder: l.findDatabaseFolder(database, game)}
	for _, definition := range game {
		uses.counted.add(definition.Records, definition.Key)
		if definition.Title != "" {
			uses.titled++
		}
		if definition.Description != "" {
			uses.described++
		}
	}

	if l.fieldUses.byDatabase == nil {
		l.fieldUses.byDatabase = map[string]*fieldUses{}
	}
	l.fieldUses.byDatabase[database.Key] = uses

	return uses
}

// makeNewKey returns the key of a new definition of a mod's by the name typed for it: the mod's
// folder and the name, and where the database's files declare a namespace, the mod's folder as
// the namespace with the first number that no key has after it. It is "" for a name of no letter.
func (l *LoadOrder) makeNewKey(database *schema.Database, root files.Root, name string) string {
	prefix, slug := nameFromFolder(root), files.ToSlug(name)
	switch {
	case slug == "":
		return ""
	case !database.NeedsNamespace:
		return prefix + "_" + slug
	}

	next := 1
	for _, key := range l.ListKeys(database.Key, "") {
		number, found := strings.CutPrefix(key, prefix+".")
		if taken, err := strconv.Atoi(number); found && err == nil {
			next = max(next, taken+1)
		}
	}

	return prefix + "." + strconv.Itoa(next)
}

// listNewTexts returns the texts a new definition with a key shows, with no text yet: its title,
// its description, and one for each other field of its own block that takes a localization key
// and that the game's definitions write or the database's TextKeys name.
func (l *LoadOrder) listNewTexts(
	database *schema.Database, uses *fieldUses, written []WrittenField, key string,
) []NewText {
	title := makeNewText(written, l.Schema.TitleFields, key, cmp.Or(placeKey(database.TitleKey, key), key), uses.titled)
	title.Label = "Name"
	ownDescription := cmp.Or(placeKey(database.DescriptionKey, key), title.Key+descriptionEnding)
	description := makeNewText(written, l.Schema.DescriptionFields, key, ownDescription, uses.described)
	description.Label = "Description"

	texts := []NewText{title, description}
	for _, fieldKey := range slices.Sorted(maps.Keys(database.Fields)) {
		workedOut := placeKey(database.TextKeys[fieldKey], key)
		isShown := workedOut != "" || findWrittenField(written, fieldKey).Count > 0
		isNamed := slices.Contains(slices.Concat(l.Schema.TitleFields, l.Schema.DescriptionFields), fieldKey)
		if database.Fields[fieldKey].TakenValue() != schema.ValueLocalization || isNamed || !isShown {
			continue
		}

		text := makeNewText(written, []string{fieldKey}, key, workedOut, 0)
		text.Label = schema.ToLabel(fieldKey)
		texts = append(texts, text)
	}

	return texts
}

// makeNewText returns a text of a new definition that is named by the most written of the given
// fields. workedOut is the localization key the game works out for it from the definition's key,
// which the text has unless most of the shown definitions that show such a text write the field:
// then the definition writes it too, with a key as the game's write theirs.
func makeNewText(written []WrittenField, fields []string, key, workedOut string, shown int) NewText {
	most := WrittenField{Key: fields[0]}
	for _, field := range fields {
		if found := findWrittenField(written, field); found.Count > most.Count {
			most = found
		}
	}

	if workedOut != "" && most.Count*2 <= shown {
		return NewText{Field: most.Key, Key: workedOut}
	}

	textKey := schema.KeyPlace + "_" + most.Key
	if strings.Contains(most.MostWritten, schema.KeyPlace) {
		textKey = most.MostWritten
	}

	return NewText{Field: most.Key, Key: placeKey(textKey, key), IsWritten: true}
}

// findWrittenField returns how a field is written among the given fields, and one of no count where
// none of them is it.
func findWrittenField(written []WrittenField, key string) WrittenField {
	position := slices.IndexFunc(written, func(field WrittenField) bool { return field.Key == key })
	if position < 0 {
		return WrittenField{Key: key}
	}

	return written[position]
}

// listNewFields returns the fields a new definition may start with, but those that name its texts,
// those the options tick first. A field the options give a value starts with that one.
func listNewFields(
	database *schema.Database, written []WrittenField, made NewDefinition, options NewDefinitionOptions,
) []NewField {
	keys := slices.Collect(maps.Keys(database.Fields))
	for _, field := range written {
		keys = append(keys, field.Key)
	}
	slices.Sort(keys)

	var fields []NewField
	for _, key := range slices.Compact(keys) {
		if slices.ContainsFunc(made.Texts, func(text NewText) bool { return text.Field == key }) {
			continue
		}

		field := NewField{
			WrittenField: giveValues(findWrittenField(written, key), key, options.Values),
			Field:        database.Fields[key], IsTicked: slices.Contains(options.Fields, key),
		}
		if options.Fields == nil {
			isRequired := field.Field != nil && field.Field.Required
			field.IsTicked = isRequired || made.GameCount > 0 && field.Count == made.GameCount
		}
		fields = append(fields, field)
	}

	slices.SortStableFunc(fields, func(field, other NewField) int {
		switch {
		case field.IsTicked != other.IsTicked && field.IsTicked:
			return -1
		case field.IsTicked != other.IsTicked:
			return 1
		}

		return cmp.Compare(other.Count, field.Count)
	})

	return fields
}

// giveValues returns a written field with the values given to it and to the fields of its block,
// each by the keys that lead to it.
func giveValues(field WrittenField, at string, values map[string]string) WrittenField {
	if value, isGiven := values[at]; isGiven {
		field.MostWritten = value
	}

	field.Fields = slices.Clone(field.Fields)
	for position, inner := range field.Fields {
		field.Fields[position] = giveValues(inner, at+"/"+inner.Key, values)
	}

	return field
}

// listNewPictures returns the fields of a new definition, its own and those of their blocks, whose
// value the game's definitions write most names a picture or an icon. Only a ticked field starts
// with a picture.
func (l *LoadOrder) listNewPictures(database *schema.Database, counted fieldCount, made NewDefinition) []NewPicture {
	var pictures []NewPicture
	var add func(field WrittenField, fieldPath string, isTicked bool)
	add = func(field WrittenField, fieldPath string, isTicked bool) {
		if textures := l.listNewTextures(database, counted, fieldPath); len(textures) > 0 {
			picture := NewPicture{Field: fieldPath, Textures: textures}
			if isTicked {
				picture.Texture, _ = l.findFieldTexture(database, field.Key, placeKey(field.MostWritten, made.Key))
			}
			pictures = append(pictures, picture)
		}
		for _, inner := range field.Fields {
			add(inner, fieldPath+"/"+inner.Key, isTicked)
		}
	}

	for _, field := range made.Fields {
		add(field.WrittenField, field.Key, field.IsTicked)
	}

	return pictures
}

// listNewTextures returns the textures the game's definitions write in a field, named as the
// options' Values name one, the most written first and no more than a dialog shows. It has none
// where the value written most names no picture.
func (l *LoadOrder) listNewTextures(database *schema.Database, counted fieldCount, fieldPath string) []NewTexture {
	const limit = 60

	field := &counted
	for key := range strings.SplitSeq(fieldPath, "/") {
		if field = field.fields[key]; field == nil {
			return nil
		}
	}
	key := path.Base(fieldPath)

	counts := maps.Clone(field.asWritten)
	delete(counts, "") // a block names no texture
	mostWritten := ""
	for value, count := range counts {
		if count > counts[mostWritten] || count == counts[mostWritten] && value < mostWritten {
			mostWritten = value
		}
	}
	// Most fields name no picture, so one is asked of its most written value before all are sorted.
	if _, ok := l.findFieldTexture(database, key, mostWritten); !ok {
		return nil
	}

	values := slices.SortedFunc(maps.Keys(counts), func(value, other string) int {
		return cmp.Or(cmp.Compare(counts[other], counts[value]), cmp.Compare(value, other))
	})

	var textures []NewTexture
	for _, value := range values {
		if texture, ok := l.findFieldTexture(database, key, value); ok && len(textures) < limit {
			textures = append(textures, NewTexture{Value: value, Path: texture})
		}
	}

	return textures
}

// findFieldTexture returns the path on disk of the picture a value of a field names: a texture's
// path, or in a field that names an icon, the name of one of its database's icons, as a trait's
// icon = brave.dds names gfx/interface/icons/traits/brave.dds.
func (l *LoadOrder) findFieldTexture(database *schema.Database, key, value string) (string, bool) {
	if found, ok := l.FindTexture(value); ok || value == "" || database.Icon == "" {
		return found, ok
	}
	if !slices.Contains(l.Schema.IconFields, key) {
		return "", false
	}

	return l.FindTexture(placeKey(database.Icon, strings.TrimSuffix(value, path.Ext(value))))
}

// writeNewLines returns the lines a new definition adds to its script file, with no indentation.
func writeNewLines(made NewDefinition, database *schema.Database) []string {
	// Before a name is typed, the key's place shows what it is the key of, as the game's doc files
	// write a placeholder: <trait>.
	key := cmp.Or(made.Key, "<"+database.SingularLabel+">")
	lines := []string{key + " = {"}
	for _, text := range made.Texts {
		if text.Text != "" && text.IsWritten {
			lines = append(lines, text.Field+" = "+text.Key)
		}
	}
	for _, field := range made.Fields {
		if field.IsTicked {
			lines = append(lines, writeNewField(field.WrittenField, key, database.Fields[field.Key])...)
		}
	}

	return append(lines, "}")
}

// writeNewField returns the lines a new definition with a key starts a field with: the value the
// game's definitions write there most, or a block of the fields each of their blocks writes. A
// field none of them writes is a block, unless the schema says it takes a plain value.
func writeNewField(written WrittenField, key string, field *schema.Field) []string {
	blocks := []string{"", schema.ValueTriggers, schema.ValueEffects, schema.ValueModifiers, schema.ValueFields}
	switch {
	case written.MostWritten != "":
		return []string{written.Key + " = " + quoteValue(placeKey(written.MostWritten, key))}
	case written.Count == 0 && field != nil && len(field.Fields) == 0 && !slices.Contains(blocks, field.Value):
		plain := map[string]string{schema.ValueNumber: "0", schema.ValueBoolean: "yes"}

		return []string{written.Key + " = " + cmp.Or(plain[field.TakenValue()], `""`)}
	}

	lines := []string{written.Key + " = {"}
	for _, inner := range written.Fields {
		if inner.Count == written.Count {
			lines = append(lines, writeNewField(inner, key, nil)...)
		}
	}

	return append(lines, "}")
}

// quoteValue returns a value as script writes it, in quotes where it holds what a plain word
// cannot.
func quoteValue(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t/\"#={}") {
		return value
	}

	return `"` + value + `"`
}

// findDatabaseFolder returns the folder of a database's files relative to a root, at the stage the
// game writes its definitions in, and "" where it writes none or the database has no files of its
// own.
func (l *LoadOrder) findDatabaseFolder(database *schema.Database, game []Definition) string {
	first := slices.IndexFunc(game, func(definition Definition) bool { return len(definition.Copies) > 0 })
	if first < 0 || !database.HasFiles() {
		return ""
	}

	stage := l.Mounts.Files[game[first].Copies[0].file].Stage

	return path.Join(stage, cmp.Or(database.Folder, path.Dir(database.File)))
}

// buildNewFix returns the fix that writes a new definition at the end of its script file, under
// the mod's namespace where its database needs one, and the texts it was given in the mod's
// localization file of the first language. The caret is at the definition.
func (l *LoadOrder) buildNewFix(
	database *schema.Database, modRoot files.Root, target files.File, localizationPath string, made NewDefinition,
) (Fix, error) {
	var namespaces []string
	if database.NeedsNamespace {
		namespaces = []string{nameFromFolder(modRoot)}
	}

	written, applied, err := l.addLines(target, made.Lines, namespaces, nil)
	if err != nil {
		return Fix{}, err
	}

	label := fmt.Sprintf("New %s %s", database.SingularLabel, made.Key)
	fix := Fix{
		FileEdit: FileEdit{Label: label, Parts: []EditPart{written}},
		Caret:    findLastSite(target.Path, applied, made.Lines[0]),
	}

	var localizations []loc.Localization
	for _, text := range made.Texts {
		if text.Text != "" {
			localizations = append(localizations, loc.Localization{Key: text.Key, Text: text.Text})
		}
	}

	if len(localizations) > 0 {
		texts, err := l.addLocalizations(modRoot, localizationPath, l.Languages[0], localizations)
		if err != nil {
			return Fix{}, err
		}

		fix.Parts = append(fix.Parts, texts)
	}

	return fix, nil
}
