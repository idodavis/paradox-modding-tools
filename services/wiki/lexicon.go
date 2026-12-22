package wiki

import (
	"maps"
	"slices"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
)

// A LexiconKey is a key of the game's language, as a tab of the Lexicon lists it.
type LexiconKey struct {
	// Tab is the tab that lists the key, by the key of the tab's database.
	Tab string `json:"tab"`

	// Database is the database the key is a definition of: the tab's own, a list of the dumps, or
	// one whose every definition is such a key, as the scripted effects. A data function's key has
	// its data type before it, as Character.GetName.
	Database string `json:"database"`
	Key      string `json:"key"`

	// Sentence is what the game's documentation says of the key.
	Sentence string `json:"sentence,omitempty"`

	// Difference is what the game's versions after the one asked for last did to the key, as
	// patch.DifferenceAdded, and Version the version that did it. Both are empty where none was
	// asked for.
	Difference string          `json:"difference,omitempty"`
	Version    install.Version `json:"version"`
}

// A LexiconChange is what one version of the game did to a key, in words.
type LexiconChange struct {
	Version  install.Version         `json:"version"`
	Sentence []document.SentencePart `json:"sentence"`
}

// A LexiconTab is a tab of the Lexicon: a database of the dumps, by its key, with the words the
// Lexicon shows it by.
type LexiconTab struct {
	Database string `json:"database"`
	Label    string `json:"label"`

	// Noun is what the tab's keys are called, many of them, in a sentence.
	Noun string `json:"noun"`
}

// lexiconTabs are the tabs of the Lexicon, in the order it shows them. Their words are PMT's own,
// which call the data types' keys functions and the scope types scopes.
var lexiconTabs = []LexiconTab{
	{Database: schema.Effects, Label: "Effects", Noun: "effects"},
	{Database: schema.Triggers, Label: "Triggers", Noun: "triggers"},
	{Database: schema.EventTargets, Label: "Event targets", Noun: "event targets"},
	{Database: schema.ScopeTypes, Label: "Scopes", Noun: "scopes"},
	{Database: schema.Modifiers, Label: "Modifiers", Noun: "modifiers"},
	{Database: schema.OnActions, Label: "On actions", Noun: "on actions"},
	{Database: schema.DataTypes, Label: "Functions", Noun: "functions"},
}

// ListLexiconTabs returns the tabs of the Lexicon, in the order it shows them.
func (s *Service) ListLexiconTabs() []LexiconTab {
	return lexiconTabs
}

// ListLexicon returns the keys of a tab of the Lexicon, in the order of the explorer's lists. The
// tab is the key of its database, as ListLexiconTabs gives it. Given a version in since, it returns
// only the keys the later versions did something to, those they removed among them.
func (s *Service) ListLexicon(tab, since string) ([]LexiconKey, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	loadOrder := open.LoadOrder
	listed := map[string]LexiconKey{}
	for _, database := range listTabDatabases(loadOrder.Schema, tab) {
		for _, key := range listLexiconKeys(loadOrder, database) {
			lexiconKey := LexiconKey{Tab: tab, Database: database.Key, Key: key}
			if field := lookupField(loadOrder.Schema, database, key); field != nil {
				lexiconKey.Sentence = field.Description
			}

			listed[key] = lexiconKey
		}
	}

	if since != "" {
		listed = filterChanged(loadOrder, tab, listed, install.ParseVersion(since))
	}

	return slices.SortedFunc(maps.Values(listed), func(a, b LexiconKey) int {
		return schema.CompareNames(a.Key, b.Key)
	}), nil
}

// FindLexiconKey returns the key of the Lexicon that a key written in a file is, of the first tab
// that lists it, and nil where no tab does.
func (s *Service) FindLexiconKey(key string) (*LexiconKey, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	loadOrder := open.LoadOrder
	for _, tab := range lexiconTabs {
		for _, database := range listTabDatabases(loadOrder.Schema, tab.Database) {
			_, isDefined := loadOrder.Lookup(database.Key, key, "")
			if lookupField(loadOrder.Schema, database, key) != nil || len(database.Definitions) == 0 && isDefined {
				return &LexiconKey{Tab: tab.Database, Database: database.Key, Key: key}, nil
			}
		}
	}

	return nil, nil
}

// DescribeLexiconKey returns what PMT says of a key of the Lexicon, which stands in no file: the
// key, its hover card as an editor shows the key written with a plain value, and the definition it
// names. The hover card is nil for a key no source knows.
func (s *Service) DescribeLexiconKey(database, key string) (loadorder.Caret, error) {
	// A key of the Lexicon is said as it is written with a plain value.
	const isBlock = false

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.Caret{}, err
	}

	loadOrder := open.LoadOrder
	gameSchema, caret, hoverCard := loadOrder.Schema, loadorder.Caret{Word: key}, &loadorder.HoverCard{}
	asked, ok := gameSchema.Databases[database]
	if !ok {
		return caret, nil
	}

	field := lookupField(gameSchema, asked, key)
	switch {
	case field == nil:
		caret.Definition = loadOrder.FillNamed(hoverCard, document.Occurrence{Database: database, Key: key})
		if caret.Definition == nil {
			return caret, nil
		}
	case database == schema.DataTypes:
		loadorder.FillDataFunction(gameSchema, hoverCard, field)
	default:
		hoverCard.Label = asked.SingularLabel
		loadorder.FillField(gameSchema, hoverCard, field, isBlock)
	}

	hoverCard.Sentence = loadorder.TrimExamples(hoverCard.Sentence)
	hoverCard.Short = loadorder.DescribeShortly(hoverCard, caret.Definition)
	caret.HoverCard = hoverCard

	return caret, nil
}

// ListLexiconVersions returns the versions of the game whose patches PMT has, the newest first.
func (s *Service) ListLexiconVersions() ([]install.Version, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	var versions []install.Version
	for _, known := range slices.Backward(open.LoadOrder.Patches) {
		versions = append(versions, known.Version)
	}

	return versions, nil
}

// ListLexiconChanges returns what each version of the game did to a key, the newest first.
func (s *Service) ListLexiconChanges(database, key string) ([]LexiconChange, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	loadOrder := open.LoadOrder
	var changes []LexiconChange
	for position := range slices.Backward(loadOrder.Patches) {
		difference, version, ok := loadOrder.Patches[position:position+1].Lookup(database, key)
		if !ok {
			continue
		}

		// The sentence of a renamed key names its new one before the version.
		facts := []string{version.String()}
		if difference.Difference == patch.DifferenceRenamed {
			facts = []string{difference.Replacement, version.String()}
		}

		changes = append(changes, LexiconChange{
			Version:  version,
			Sentence: document.FillSentence(loadOrder.Schema.Differences[difference.Difference], facts...),
		})
	}

	return changes, nil
}

// filterChanged returns, of a tab's keys, those the versions after one did something to, each with
// the last of it, and with them the keys those versions removed.
func filterChanged(
	loadOrder *loadorder.LoadOrder, tab string, listed map[string]LexiconKey, since install.Version,
) map[string]LexiconKey {
	first, _ := slices.BinarySearchFunc(loadOrder.Patches, since, func(known patch.Patch, version install.Version) int {
		// A patch of the version asked for is before the first that counts.
		if known.Version.Compare(version) <= 0 {
			return -1
		}

		return 1
	})
	later := loadOrder.Patches[first:]

	changed := map[string]LexiconKey{}
	for _, database := range listTabDatabases(loadOrder.Schema, tab) {
		for _, known := range later {
			for _, differing := range known.KeyDifferences[database.Key] {
				difference, version, _ := later.Lookup(database.Key, differing.Key)
				lexiconKey, isKnown := listed[differing.Key]
				if !isKnown && difference.Before != nil {
					lexiconKey.Sentence = difference.Before.Description
				}

				lexiconKey.Tab, lexiconKey.Database, lexiconKey.Key = tab, database.Key, differing.Key
				lexiconKey.Difference, lexiconKey.Version = difference.Difference, version
				changed[differing.Key] = lexiconKey
			}
		}
	}

	return changed
}

// listTabDatabases returns the databases whose definitions are the keys of a tab: the tab's own
// and, in the order of their keys, each whose every definition is such a key by its key alone, as
// the scripted effects are effects.
func listTabDatabases(gameSchema *schema.Schema, tab string) []*schema.Database {
	var databases []*schema.Database
	for _, key := range slices.Sorted(maps.Keys(gameSchema.Databases)) {
		database := gameSchema.Databases[key]
		if key == tab || slices.Contains(database.ListStarKeys(tab), schema.KeyPlace) {
			databases = append(databases, database)
		}
	}

	return databases
}

// lookupField returns what the dumps list of a key of a database, a data function's by its data
// type and its key, and nil where they list nothing.
func lookupField(gameSchema *schema.Schema, database *schema.Database, key string) *schema.Field {
	if database.Key == schema.DataTypes {
		function, _ := gameSchema.LookupDataFunction(key)

		return function
	}

	return database.Definitions[key]
}

// listLexiconKeys returns the keys of the Lexicon a database holds: those the dumps list, a data
// type's functions each after its type, and else the definitions of the load order.
func listLexiconKeys(loadOrder *loadorder.LoadOrder, database *schema.Database) []string {
	var keys []string
	switch {
	case database.Key == schema.DataTypes:
		for typeKey, dataType := range database.Definitions {
			for functionKey := range dataType.Fields {
				keys = append(keys, typeKey+"."+functionKey)
			}
		}
	case len(database.Definitions) > 0:
		keys = slices.Collect(maps.Keys(database.Definitions))
	default:
		for _, definition := range loadOrder.List(database.Key, "") {
			keys = append(keys, definition.Key)
		}
	}

	return keys
}
