package loadorder

import (
	"cmp"
	"iter"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// A Definition is one named thing of a database, as a load order has it. An effect the dumps list
// is one, with no copy.
type Definition struct {
	// Database and Key are those it is defined by, which are not those it was asked by where it
	// makes the key or is taken for a definition of another database.
	Database string `json:"database"`
	Key      string `json:"key"`

	// Field is what the dumps say of the key it was asked by, and nil where they do not list it.
	Field *schema.Field `json:"field,omitempty"`

	// Title and Description are what a player reads, and Icon is the path of its texture on disk.
	// Each is "" where the definition has none.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`

	// Copies are its copies, in the order resolveCopies gives them: the one the game uses first.
	Copies []Copy `json:"copies,omitempty"`

	// KeyState is KeyStatePlain or one of the constants beside it, and "" for a definition with no
	// copy and for one that sets up another. WinnerReason says why the first copy wins.
	KeyState     string                  `json:"keyState,omitempty"`
	WinnerReason []document.SentencePart `json:"winnerReason,omitempty"`

	// Setups are the copies that say what it is like when a game begins.
	Setups []DefinitionSetup `json:"setups,omitempty"`

	// Parents are the definitions it takes from what it does not write itself, in the order it
	// names them.
	Parents []*Definition `json:"parents,omitempty"`

	// TextOf is the definition whose title or description a localization key's text is. Find alone
	// gives it.
	TextOf *Definition `json:"textOf,omitempty"`

	// CanOverride is whether the copy the game uses can be copied into a mod of the user's own, as
	// FindOverridable has it. Find alone gives it.
	CanOverride bool `json:"canOverride,omitempty"`

	// Records are what its block holds, with what is joined to it after. FillRecords alone gives
	// them.
	Records []document.Record `json:"records,omitempty"`

	// repeatedKey is a key that repeatedCopies all write and one copy alone may, where the game
	// joins the copies.
	repeatedKey    string
	repeatedCopies []Copy
}

// A DefinitionSetup is what a history or a setup file says of one definition.
type DefinitionSetup struct {
	Copy

	// ReadBy are the keys of the definitions the game reads its file for, as the bookmarks of
	// Europa Universalis V, and none in a game that reads it for every one.
	ReadBy []string `json:"readBy,omitempty"`
}

// A Reference is an occurrence that refers to a definition.
type Reference struct {
	document.Occurrence

	// Origin is the mod the reference is in, or files.OriginVanilla.
	Origin string `json:"origin"`

	// Definition is the occurrence that defines what it is written in, and nil where that is
	// nothing.
	Definition *document.Occurrence `json:"definition,omitempty"`

	file int32 // the position of its file in the mounts
}

// A madeKey is a key a definition makes, with the list it is a key of.
type madeKey struct{ list, key string }

// Lookup returns the definition that a key names in a database, or that makes the key, as a
// scripted relation makes has_relation_rival, and false where there is none. A definition of a
// database that is taken for another's is found by either's name. askedFrom is the path of the file
// the key is written in, whose own definitions stand before every other, and "" for none.
func (l *LoadOrder) Lookup(database, key, askedFrom string) (Definition, bool) {
	definition, ok := l.findDefinition(database, key, askedFrom)
	if !ok {
		return Definition{}, false
	}

	texts := newTextReader(l)
	l.fillTexts(&definition, texts)
	l.fillParents(&definition, texts, map[string]bool{})
	l.fillSetups(&definition)

	return definition, true
}

// ListTitles returns the title of the definition each reference names, as Lookup gives it with the
// reference's file as askedFrom, and "" where it names none or one with no title. Each localization
// file is read once for them all.
func (l *LoadOrder) ListTitles(references []document.Occurrence) []string {
	texts := newTextReader(l)
	titles := make([]string, len(references))
	for position, reference := range references {
		if definition, ok := l.findDefinition(reference.Database, reference.Key, reference.Site.Path); ok {
			l.fillTexts(&definition, texts)
			titles[position] = definition.Title
		}
	}

	return titles
}

// List returns every definition of a database, in the order of their keys, without the setups and
// the parents Lookup gives. One known in its own file alone is left out. Given an origin, it lists
// only those that a file of that origin defines, each still with all its copies.
func (l *LoadOrder) List(database, origin string) []Definition {
	listed, ok := l.lookupDatabase(database)
	if !ok {
		return nil
	}

	copies := map[string][]Copy{}
	for _, rootIndex := range l.Indexes {
		for found := range l.listIndexCopies(rootIndex, listed) {
			foldedKey := listed.FoldKey(found.Key)
			copies[foldedKey] = append(copies[foldedKey], found)
		}
	}

	if origin != "" {
		isOrigin := func(found Copy) bool { return found.Origin == origin }
		maps.DeleteFunc(copies, func(_ string, found []Copy) bool { return !slices.ContainsFunc(found, isOrigin) })
	}

	// A definition the dumps list has no copy, and so no origin.
	for key := range listed.Definitions {
		if copies[key] == nil && origin == "" {
			copies[key] = []Copy{}
		}
	}

	definitions, texts := l.resolveDefinitions(listed, copies), newTextReader(l)
	for position := range definitions {
		definitions[position].Field = listed.Definitions[definitions[position].Key]
		l.fillTexts(&definitions[position], texts)
	}

	return definitions
}

// CountDefinitions returns how many definitions of each database a file of an origin defines, by
// the database's key: as many as List gives of that database for the origin.
func (l *LoadOrder) CountDefinitions(origin string) map[string]int {
	keys := map[string]map[string]bool{}
	for _, rootIndex := range l.Indexes {
		if rootIndex.Root.Origin != origin {
			continue
		}

		for _, database := range rootIndex.ListDatabases() {
			listed, ok := l.lookupDatabase(database)
			if !ok {
				continue
			}

			for found := range l.listIndexCopies(rootIndex, listed) {
				if keys[database] == nil {
					keys[database] = map[string]bool{}
				}

				keys[database][listed.FoldKey(found.Key)] = true
			}
		}
	}

	counts := map[string]int{}
	for database, defined := range keys {
		counts[database] = len(defined)
	}

	return counts
}

// listIndexCopies yields the copies of a database's definitions that an index has, but those
// known in their own file alone.
func (l *LoadOrder) listIndexCopies(rootIndex *index.Index, listed *schema.Database) iter.Seq[Copy] {
	return func(yield func(Copy) bool) {
		for _, occurrence := range rootIndex.ListDefinitions(listed.Key) {
			found, ok := l.makeCopy(rootIndex, occurrence)
			if ok && !found.Local && !yield(found) {
				return
			}
		}
	}
}

// ListKeys returns the keys that name a definition where one of a database is asked for, in their
// order: those the dumps list, those of its definitions, those that the definitions of others make,
// and those of a database taken for it. askedFrom is as Lookup takes it. It lists no localization
// key, and nothing for a database the schema does not have.
func (l *LoadOrder) ListKeys(database, askedFrom string) []string {
	listed, ok := l.Schema.Databases[database]
	if !ok {
		return nil
	}

	keys := map[string]bool{}
	for key, field := range listed.Definitions {
		// A key that a definition makes is listed with that definition, which may be gone.
		if !field.Made {
			keys[key] = true
		}
	}

	for other, defining := range l.Schema.Databases {
		starKeys := defining.ListStarKeys(database)
		if other == database || defining.TakenAs == database {
			starKeys = append([]string{schema.KeyPlace}, starKeys...)
		}

		if len(starKeys) == 0 {
			continue
		}

		for _, rootIndex := range l.Indexes {
			// The definitions of a file stand together, and a game has hundreds of thousands, so
			// each file is looked up once.
			filePath, isLoaded := "", false
			for _, occurrence := range rootIndex.ListDefinitions(other) {
				if occurrence.Site.Path != filePath {
					filePath = occurrence.Site.Path
					position, ok := l.Mounts.FindFile(filePath)
					isLoaded = ok && l.Mounts.IsLoaded(position)
				}
				if !isLoaded || occurrence.Local && filePath != askedFrom {
					continue
				}

				for _, starKey := range starKeys {
					keys[placeKey(starKey, occurrence.Key)] = true
				}
			}
		}
	}

	return slices.Sorted(maps.Keys(keys))
}

// ListLocalizationKeys returns the localization keys that begin with a text, in their order, in
// the languages the load order reads.
func (l *LoadOrder) ListLocalizationKeys(start string) []string {
	var keys []string
	for _, rootIndex := range l.Indexes {
		keys = append(keys, rootIndex.ListLocalizationKeys(start)...)
	}

	slices.Sort(keys)

	return slices.Compact(keys)
}

// ListReferences returns each occurrence that refers to the definition a key names in a database,
// and to a key it makes, in the order of the roots and of their files. askedFrom is as Lookup takes
// it.
func (l *LoadOrder) ListReferences(database, key, askedFrom string) []Reference {
	definition, ok := l.findDefinition(database, key, askedFrom)
	defining := l.Schema.Databases[definition.Database]
	if !ok || defining == nil || len(definition.Copies) == 0 {
		return l.listWritten(database, key)
	}

	references := l.listWritten(definition.Database, definition.Key)
	if defining.TakenAs != "" {
		references = append(references, l.listWritten(defining.TakenAs, definition.Key)...)
	}

	for _, made := range listMade(defining, definition.Key) {
		references = append(references, l.listWritten(made.list, made.key)...)
	}

	// A definition its own file alone knows is referred to there and nowhere else.
	if first := definition.Copies[0]; first.Local {
		references = slices.DeleteFunc(references, func(reference Reference) bool {
			return reference.Site.Path != first.Site.Path
		})
	}

	return references
}

// listMade returns the keys that a key of a database makes by the database's star keys, as
// has_relation_rival of the triggers for the scripted relation rival.
func listMade(defining *schema.Database, key string) []madeKey {
	var made []madeKey
	textList := cmp.Or(defining.TakenAs, defining.Key)
	for _, list := range []string{schema.Triggers, schema.Effects, schema.Modifiers, textList} {
		for _, starKey := range defining.ListStarKeys(list) {
			made = append(made, madeKey{list: list, key: defining.FillStarKey(starKey, key)})
		}
	}

	return made
}

// listWritten returns each occurrence that refers to a database's key as it is written.
func (l *LoadOrder) listWritten(database, key string) []Reference {
	var references []Reference
	for _, rootIndex := range l.Indexes {
		for _, occurrence := range rootIndex.ListOccurrences(database, key, document.RoleRefers) {
			position, ok := l.Mounts.FindFile(occurrence.Site.Path)
			if !ok || !l.Mounts.Has(position) {
				continue
			}

			reference := Reference{Occurrence: occurrence, Origin: rootIndex.Root.Origin, file: position}
			if holder, ok := rootIndex.FindHolder(occurrence); ok {
				reference.Definition = &holder
			}

			references = append(references, reference)
		}
	}

	slices.SortStableFunc(references, func(reference, other Reference) int {
		paths := strings.Compare(l.Mounts.Files[reference.file].RelativePath, l.Mounts.Files[other.file].RelativePath)

		return cmp.Or(l.Mounts.CompareRoots(reference.file, other.file), paths)
	})

	return references
}

// findDefinition returns the definition Lookup does, with its copies resolved and no text, setup or
// parent.
func (l *LoadOrder) findDefinition(database, key, askedFrom string) (Definition, bool) {
	asked, ok := l.lookupDatabase(database)
	if !ok {
		return Definition{}, false
	}

	field := asked.Definitions[key]
	for _, named := range l.listNamed(database, key) {
		copies := l.listKnownCopies(named.Database, named.Key, askedFrom)
		if len(copies) == 0 {
			continue
		}

		defining, _ := l.lookupDatabase(named.Database)
		definition := l.resolveDefinitions(defining, map[string][]Copy{named.Key: copies})[0]
		definition.Field = field

		return definition, true
	}

	return Definition{Database: database, Key: key, Field: field}, field != nil
}

// listNamed returns the definitions that a database's key may name, the one to take first first:
// its own database's, those that would make it, and those of a database taken for its own.
func (l *LoadOrder) listNamed(database, key string) []schema.StarKeyMatch {
	named := append([]schema.StarKeyMatch{{Database: database, Key: key}}, l.Schema.ListStarKeyMatches(database, key)...)
	var others []schema.StarKeyMatch
	for other, taken := range l.Schema.Databases {
		if taken.TakenAs == database {
			others = append(others, schema.StarKeyMatch{Database: other, Key: key})
		}
	}

	slices.SortFunc(others, func(match, other schema.StarKeyMatch) int {
		return strings.Compare(match.Database, other.Database)
	})

	return append(named, others...)
}

// listKnownCopies returns the copies of a database's key that a file knows: its own definition
// alone where it has one for itself, and else every copy that is no other file's own. Of a
// localization key they are those in one language, the first of the load order's that has one the
// game reads.
func (l *LoadOrder) listKnownCopies(database, key, askedFrom string) []Copy {
	copies := l.listCopies(database, key)
	isOwn := func(current Copy) bool { return current.Local && current.Site.Path == askedFrom }
	if position := slices.IndexFunc(copies, isOwn); position >= 0 {
		return copies[position : position+1]
	}

	if database != l.localizations.Key {
		return slices.DeleteFunc(copies, func(current Copy) bool { return current.Local })
	}

	for _, language := range l.Languages {
		isRead := func(current Copy) bool { return current.Language == language && l.Mounts.IsLoaded(current.file) }
		if slices.ContainsFunc(copies, isRead) {
			return filterLanguage(copies, language)
		}
	}

	if len(copies) > 0 {
		return filterLanguage(copies, copies[0].Language)
	}

	return nil
}

func filterLanguage(copies []Copy, language loc.Language) []Copy {
	return slices.DeleteFunc(copies, func(current Copy) bool { return current.Language != language })
}

// resolveDefinitions returns the definitions of a database that the given copies are of, by key, in
// the order of their keys. Each has the key its first copy writes.
func (l *LoadOrder) resolveDefinitions(database *schema.Database, copies map[string][]Copy) []Definition {
	var definitions []Definition
	for _, key := range slices.Sorted(maps.Keys(copies)) {
		definition := Definition{Database: database.Key, Key: key, Copies: l.resolveCopies(database, copies[key])}
		if len(definition.Copies) > 0 {
			definition.Key = definition.Copies[0].Key
		}

		if database.SetsUp == "" && len(definition.Copies) > 0 {
			definition.KeyState = resolveKeyState(definition.Copies)
			definition.WinnerReason = l.describeWinner(database, definition.Copies)
		}

		definitions = append(definitions, definition)
	}

	l.findRepeatedKeys(database, definitions)

	return definitions
}

// findRepeatedKeys sets each definition as a conflict whose joined copies, of a mod and another mod
// or the game, write a key that one copy alone may.
func (l *LoadOrder) findRepeatedKeys(database *schema.Database, definitions []Definition) {
	var fieldKeys []string
	for key, field := range database.Fields {
		if field.Once {
			fieldKeys = append(fieldKeys, key)
		}
	}

	if len(fieldKeys) == 0 {
		return
	}

	slices.Sort(fieldKeys)
	var merged []*Definition
	var paths []string
	for position := range definitions {
		if taken := definitions[position].listTaken(); hasSeveralOrigins(taken) {
			merged = append(merged, &definitions[position])
			for _, current := range taken {
				paths = append(paths, current.Site.Path)
			}
		}
	}

	walked := l.walkFiles(paths)
	for _, definition := range merged {
		for _, fieldKey := range fieldKeys {
			isKey := func(record document.Record) bool { return record.Key == fieldKey }
			writing := slices.DeleteFunc(definition.listTaken(), func(current Copy) bool {
				record, _ := walked[current.Site.Path].FindDefinition(current.Occurrence)

				return !slices.ContainsFunc(record.Records, isKey)
			})
			if hasSeveralOrigins(writing) && definition.repeatedKey == "" {
				definition.KeyState, definition.repeatedKey, definition.repeatedCopies = KeyStateConflict, fieldKey, writing
			}
		}
	}
}

// listTaken returns the copies the game uses, and of a definition it uses none of the first copy.
func (d *Definition) listTaken() []Copy {
	var taken []Copy
	for position, current := range d.Copies {
		if current.isTaken || position == 0 {
			taken = append(taken, current)
		}
	}

	return taken
}

// listOwnReferences returns each reference written straight in the block of a copy the game uses.
func (d *Definition) listOwnReferences() []document.Occurrence {
	var references []document.Occurrence
	for _, current := range d.listTaken() {
		for _, held := range current.index.ListHeld(current.Occurrence) {
			if held.Own && held.Holder == current.Position {
				references = append(references, held)
			}
		}
	}

	return references
}

// fillParents gives a definition the definitions it names as its parents, each with its own in
// turn. found holds those above it, so that a type named as its own base ends there.
func (l *LoadOrder) fillParents(definition *Definition, texts *textReader, found map[string]bool) {
	// A template writes what a widget does.
	database := l.Schema.Databases[definition.Database]
	if definition.Database == schema.GUITemplates {
		database = l.Schema.Databases[schema.GUITypes]
	}

	if database == nil {
		return
	}

	place := definition.Database + " " + definition.Key
	found[place] = true
	for _, reference := range definition.listOwnReferences() {
		field := database.Fields[reference.Field]
		if field == nil || field.Relation != schema.RelationParent {
			continue
		}

		parent, ok := l.findDefinition(reference.Database, reference.Key, reference.Site.Path)
		if ok && !found[parent.Database+" "+parent.Key] {
			l.fillTexts(&parent, texts)
			l.fillParents(&parent, texts, found)
			definition.Parents = append(definition.Parents, &parent)
		}
	}

	delete(found, place)
}

// fillSetups gives a definition what the files the game reads say it is like when a game begins, in
// the order it reads them.
func (l *LoadOrder) fillSetups(definition *Definition) {
	for _, key := range slices.Sorted(maps.Keys(l.Schema.Databases)) {
		database := l.Schema.Databases[key]
		if database.SetsUp != definition.Database {
			continue
		}

		for _, current := range l.resolveCopies(database, l.listCopies(key, definition.Key)) {
			if current.isTaken {
				readBy := l.listReadBy(l.Mounts.Files[current.file], map[string]bool{})
				definition.Setups = append(definition.Setups, DefinitionSetup{Copy: current, ReadBy: readBy})
			}
		}
	}
}

// listReadBy returns the keys of the definitions, as bookmarks, that the game reads a file of its
// setup for, in their order: those that name a folder the file is in, and those each file that
// includes it is read for. found holds the paths asked of so far. Any other file has none.
func (l *LoadOrder) listReadBy(file files.File, found map[string]bool) []string {
	relativePath := file.PathBelowStage()
	setup, ok := l.Schema.FindSetupDatabase(relativePath)
	if !ok || found[relativePath] {
		return nil
	}

	found[relativePath] = true
	var keys []string
	for named := strings.TrimSuffix(relativePath, path.Ext(relativePath)); named != "."; named = path.Dir(named) {
		for _, reference := range l.listWritten(schema.ValueFile, named) {
			position, _ := l.Mounts.FindFile(reference.Site.Path)
			switch {
			case !l.Mounts.IsLoaded(position):
			case reference.Definition != nil && reference.Definition.Database == setup.ReadBy:
				keys = append(keys, reference.Definition.Key)
			case reference.Definition == nil:
				keys = append(keys, l.listReadBy(l.Mounts.Files[position], found)...)
			}
		}
	}

	slices.Sort(keys)

	return slices.Compact(keys)
}
