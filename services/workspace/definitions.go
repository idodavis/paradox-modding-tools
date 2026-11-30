// definitions.go reads what the game shows of a definition: a text as the
// one line a player reads, a definition's picture and the painting behind
// it, and the number a script value stands for.

package workspace

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/texture"
)

// unshown stands in a one-line text for what only the running game can fill
// in and no words can say: a text nested past maxTextDepth.
const unshown = "…"

// maxJoinedTexts is how many texts of a customizable localization a
// one-line text lists before it ends in "or another". One of CK3's shows 300.
const maxJoinedTexts = 3

// callTexts holds the data functions that show a text of what a call names,
// each with the key of that text. "" is the title of the definition the call
// reached. A pattern is filled with the key the call writes.
var callTexts = map[string]string{
	"GetName": "",
	// CK3's [GetScheme('murder').GetTypeName]
	"GetTypeName": "",
	// EU5's [Localize('game_concept_royal_marriages')]
	"Localize": "%s",
	// EU5's [ShowSpecialStatusNamePlural('elector')] shows elector_plural
	"ShowSpecialStatusNamePlural": "%s_plural",
}

// shownArgument is a data function that shows one of its two arguments as
// written, under a tooltip the other names. No games means every game.
type shownArgument struct {
	Function string
	Games    []string
	Position int
}

// shownArguments holds those functions. CK3 and Vic3 write Glossary's two
// arguments in opposite orders, and EU5 writes none.
var shownArguments = []shownArgument{
	// Vic3's [Concept('concept_state', '$concept_states|q$')]
	{Function: "Concept", Position: 1},
	// CK3's [Glossary('Genghis Khan', 'GENGHIS_KHAN_GLOSS')]
	{Function: "Glossary", Games: []string{game.CK3}, Position: 0},
	// Vic3's [Glossary('glossary_decembrists', 'Decembrists')]
	{Function: "Glossary", Games: []string{game.Vic3}, Position: 1},
}

// iconEnding ends the name of a data function that shows an icon, as
// GetTextIcon.
const iconEnding = "Icon"

// A customizable localization holds a block for each text it can show,
// which names the text's localization key.
const (
	customTextBlock = "text"
	customTextKey   = "localization_key"
)

// FlattenText returns a text of the game as the one line a player reads.
// Nested keys are filled in, a break is a space, and formats and icons are
// left out. A data call is the name of the concept or definition it shows,
// or the texts of its customizable localization joined by "or". Any other
// call, and a key no message holds, is what the game fills in, in words
// between brackets, as the game's files write a call: "A New [dynasty name]
// Dynasty".
func (s *Session) FlattenText(mods *index.Index, text string) string {
	return strings.Join(strings.Fields(s.flattenText(mods, text, 0, nil, nil)), " ")
}

// FillText returns the text of a localization key as FlattenText does, with
// each argument the game fills in, as $AMOUNT$, given its value. It returns
// "" for a key no message holds.
func (s *Session) FillText(mods *index.Index, key string, values map[string]string) string {
	text, _, ok := s.LookupText(mods, key)
	if !ok {
		return ""
	}

	return strings.Join(strings.Fields(s.flattenText(mods, text, 0, nil, values)), " ")
}

func (s *Session) flattenText(mods *index.Index, text string, depth int, customs []index.Site, values map[string]string) string {
	if depth > maxTextDepth {
		return unshown
	}

	var line strings.Builder
	formatEnd := 0
	for _, segment := range loc.Segments(text, 0) {
		// The markup inside a format's name follows the format's segment.
		if segment.Span.Start < formatEnd {
			continue
		}

		switch segment.Markup {
		case loc.MarkupText:
			line.WriteString(segment.Text)
		case loc.MarkupBreak:
			line.WriteByte(' ')
		case loc.MarkupFormat:
			formatEnd = segment.Span.End
		case loc.MarkupCall:
			text := s.describeCall(mods, segment.Call, depth, customs)
			if text == unshown && segment.Call != nil {
				text = describeFill(s.describeWords(mods, segment.Call, depth))
			}

			line.WriteString(text)
		case loc.MarkupKey:
			line.WriteString(s.flattenKey(mods, segment.Text, depth, customs, values))
		}
	}

	return line.String()
}

// flattenKey returns what a $KEY$ in a text shows: its message, else the
// given value, else the key in words between brackets, which the game fills
// in at run time.
func (s *Session) flattenKey(mods *index.Index, key string, depth int, customs []index.Site, values map[string]string) string {
	if value, ok := values[key]; ok {
		return value
	}

	message, _, ok := s.LookupText(mods, key)
	if !ok {
		return describeFill(lang.ToPhrase(key))
	}

	return s.flattenText(mods, message, depth+1, customs, nil)
}

// describeFill returns what the running game fills into a one-line text, in
// words between brackets. It is "…" where there are no words.
func describeFill(words string) string {
	if words == "" {
		return unshown
	}

	return "[" + words + "]"
}

// describeCall returns a data call as a line of text says it: "" for an
// icon, the argument a Concept or Glossary call shows, the title of the
// concept or the definition it reached, the text of the key it writes, or
// the texts of its customizable localization. A call that reaches none of
// those but is given localization keys shows their texts joined by "or":
// CK3's AddLocalizationIf shows its key's text when its condition holds,
// and SelectLocalization one of two. Any other call is "…".
func (s *Session) describeCall(mods *index.Index, call *jomini.Call, depth int, customs []index.Site) string {
	if call == nil {
		return unshown
	}

	last := call.Steps[len(call.Steps)-1]
	function := lang.TrimEndings(last.Text)
	pattern, isText := callTexts[function]
	_, isShow := lang.ParseShownType(function)
	isTitle := isText && pattern == "" || isShow
	isKey := pattern != "" && len(last.Arguments) == 1 && last.Arguments[0].Quoted
	shown := slices.IndexFunc(shownArguments, func(row shownArgument) bool {
		return row.Function == function && (len(row.Games) == 0 || slices.Contains(row.Games, s.Game.ID))
	})
	switch {
	case function == spaceCall:
		return " "

	case shown >= 0 && len(last.Arguments) == 2:
		return s.flattenText(mods, last.Arguments[shownArguments[shown].Position].Text, depth+1, customs, nil)

	case strings.HasSuffix(function, iconEnding):
		return ""

	case isKey:
		if text, _, ok := s.LookupText(mods, strings.Replace(pattern, "%s", last.Arguments[0].Text, 1)); ok {
			return s.flattenText(mods, text, depth+1, customs, nil)
		}

		return unshown
	}

	references := s.Schema.ListCallReferences(*call, "")
	if len(call.Steps) == 1 && len(last.Arguments) == 0 {
		references = append(references, lang.Reference{Database: s.Schema.Concepts, Name: last.Text})
	}

	for _, reference := range references {
		winner, ok := mods.FindKept(s.Schema, reference)
		switch {
		case !ok:
		case reference.Database == lang.CustomLocalization:
			return s.describeCustom(mods, winner.Site, depth, customs)
		case reference.Database == s.Schema.Concepts || isTitle:
			return s.flattenText(mods, s.LookupDefinitionText(mods, winner.Site, lang.TitleKey), depth+1, customs, nil)
		}
	}

	var texts []string
	for _, argument := range last.Arguments {
		if text, _, ok := s.LookupText(mods, argument.Text); argument.Quoted && ok {
			texts = append(texts, strings.TrimSpace(s.flattenText(mods, text, depth+1, customs, nil)))
		}
	}

	if len(texts) > 0 {
		return lang.JoinList(texts, "or")
	}

	return unshown
}

// ExplainCall returns what a data call puts in a text, in plain words. It is
// the title or the texts FlattenText gives the call where it knows them, and
// for a function built of two gendered parts those parts with a slash, as
// "her/his". A function asked of something a
// quoted argument names says that thing by its title, else by the argument
// in words: "Hussite" for ShowReligionName('hussite'), "relation to me" for
// Custom('RelationToMe'). Any other call is its functions without Get and
// their endings, after what it is asked of where that is a saved scope or a
// named thing: "actor's faith adjective" for actor.GetFaith.GetAdjective, and
// its last function alone where it is asked of nothing named. It returns ""
// for no call and for a function that shows an icon.
func (s *Session) ExplainCall(mods *index.Index, call *jomini.Call) string {
	if call == nil {
		return ""
	}

	known := strings.TrimSpace(s.describeCall(mods, call, 0, nil))
	if !strings.Contains(known, unshown) {
		return known
	}

	return s.describeWords(mods, call, 0)
}

// describeWords returns a data call in words, as ExplainCall does for a call
// FlattenText cannot say. depth counts the texts the call is nested in, as
// flattenText's does, so a title that names itself ends.
func (s *Session) describeWords(mods *index.Index, call *jomini.Call, depth int) string {
	last := call.Steps[len(call.Steps)-1]
	function := lang.DropGetter(lang.TrimEndings(last.Text))
	parts := strings.Fields(lang.ToPhrase(function))
	gendered := 0
	for gendered < len(parts) && slices.Contains(lang.Gendered, parts[gendered]) {
		gendered++
	}

	if gendered >= 2 {
		return strings.Join(parts[:gendered], "/")
	}

	owner, position := s.findCallOwner(mods, call, depth)
	if owner == "" {
		return strings.Join(parts, " ")
	}

	var words []string
	for _, step := range call.Steps[position+1:] {
		words = append(words, lang.ToPhrase(lang.DropGetter(lang.TrimEndings(step.Text))))
	}

	if len(words) == 0 {
		return owner
	}

	return owner + "'s " + strings.Join(words, " ")
}

// findCallOwner returns what a data call is asked of, in words: the title of
// the definition its first quoted argument names, else that argument in
// words, else its first step where that is a saved scope, which the games
// write in lower case. It also returns the position of the step that names
// it. It returns "" if the call names nothing.
func (s *Session) findCallOwner(mods *index.Index, call *jomini.Call, depth int) (string, int) {
	for position, step := range call.Steps {
		quoted := slices.IndexFunc(step.Arguments, func(argument jomini.Argument) bool { return argument.Quoted })
		if quoted < 0 {
			continue
		}

		for _, reference := range s.Schema.ListCallReferences(*call, "") {
			if winner, ok := mods.FindKept(s.Schema, reference); ok && reference.Name == step.Arguments[quoted].Text {
				text := s.LookupDefinitionText(mods, winner.Site, lang.TitleKey)
				if title := strings.TrimSpace(s.flattenText(mods, text, depth+1, nil, nil)); title != "" {
					return title, position
				}
			}
		}

		return lang.ToPhrase(step.Arguments[quoted].Text), position
	}

	if scope := call.Steps[0].Text; len(call.Steps) > 1 && scope == strings.ToLower(scope) {
		return lang.ToPhrase(scope), 0
	}

	return "", 0
}

// describeCustom returns the texts a customizable localization can show,
// each once, joined by "or", as "daughter or son". Past maxJoinedTexts the
// rest are "another". It returns "…" if its file cannot be read, and for one
// of the customizable localizations already being described: CK3's
// MyCharacterIntroductionNoComma shows itself for a spouse or a parent.
func (s *Session) describeCustom(mods *index.Index, custom index.Site, depth int, customs []index.Site) string {
	tree, statement, err := s.FindStatement(mods, custom)
	if err != nil || slices.Contains(customs, custom) {
		return unshown
	}

	customs = append(customs, custom)

	var texts []string
	for child := range tree.Children(statement) {
		if len(texts) == maxJoinedTexts+1 {
			texts[maxJoinedTexts] = "another"

			break
		}

		key, _ := tree.FindChildValue(child, customTextKey)
		message, _, ok := s.LookupText(mods, key)
		if tree.Text(tree.Statements[child].Key) != customTextBlock || !ok {
			continue
		}

		text := strings.TrimSpace(s.flattenText(mods, message, depth+1, customs, nil))
		if text != "" && !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}

	return lang.JoinList(texts, "or")
}

// LookupTitle returns a definition's title as one line. It returns "" for a
// definition with no title, and for a title that is nothing but what the
// running game fills in.
func (s *Session) LookupTitle(mods *index.Index, definition index.Site) string {
	title := s.FlattenText(mods, s.LookupDefinitionText(mods, definition, lang.TitleKey))
	if title == "" {
		title = s.findLevelTitle(mods, mods.ToReference(definition))
	}

	written := title
	for {
		before, rest, isFill := strings.Cut(written, "[")
		_, after, isClosed := strings.Cut(rest, "]")
		if !isFill || !isClosed {
			break
		}

		written = before + after
	}

	if strings.Trim(written, unshown+" ") == "" {
		return ""
	}

	return title
}

// levelTitles holds the definitions no text names, which the game names by
// the group whose list holds them and their level, their place in that list
// (Vic3's power_bloc_principle_groups.md: "The order of principles defines
// each principle's Level"). The game builds the name in its code, which no
// file shows, so it is written as the group's title and the level.
var levelTitles = []struct{ Database, Group, List string }{
	{Database: "power_bloc_principles", Group: "power_bloc_principle_groups", List: "levels"},
}

// findLevelTitle returns the title of a definition levelTitles names, as
// "Freedom of Movement III". It returns "" for any other definition.
func (s *Session) findLevelTitle(mods *index.Index, reference lang.Reference) string {
	for _, row := range levelTitles {
		if row.Database != reference.Database {
			continue
		}

		for _, group := range mods.ListKept(s.Schema, row.Group) {
			tree, statement, err := s.FindStatement(mods, group.Site)
			if err != nil {
				continue
			}

			list, ok := tree.FindChild(statement, row.List)
			if !ok {
				continue
			}

			levels := slices.Collect(tree.Children(list))
			position := slices.IndexFunc(levels, func(level int32) bool {
				return tree.Unquoted(tree.Statements[level].Value) == reference.Name
			})
			if title := s.LookupTitle(mods, group.Site); position >= 0 && title != "" {
				return title + " " + lang.ToRoman(position+1)
			}
		}
	}

	return ""
}

// LookupModifierTitle returns a modifier's name in the game's words, as one
// line: the text its format's prefix key names without that key's ending,
// else the text of the first key the game builds from the modifier's name.
// It returns "" where no text names the modifier.
func (s *Session) LookupModifierTitle(mods *index.Index, key string) string {
	reference := lang.Reference{Database: s.Schema.ModifierDatabase(), Name: key}
	if winner, ok := mods.FindKept(s.Schema, reference); ok {
		if tree, statement, err := s.FindStatement(mods, winner.Site); err == nil {
			prefix, _ := tree.FindChildValue(statement, lang.ModifierPrefix)
			text, _, _ := s.LookupText(mods, strings.TrimSuffix(prefix, lang.ModifierPrefixEnding))
			if title := s.FlattenText(mods, text); title != "" {
				return title
			}
		}
	}

	return s.FlattenText(mods, s.resolveText(mods, "", reference, lang.TitleKey))
}

// maxValueDepth is how many script values one may name in turn before its
// number is taken as not known.
const maxValueDepth = 8

// ResolveScriptValue returns the one number a script value stands for,
// through values that name another. It returns false where the game keeps no
// such value, where the value is a block that computes its number, and where
// values name each other.
func (s *Session) ResolveScriptValue(mods *index.Index, name string) (float64, bool) {
	for range maxValueDepth {
		winner, ok := mods.FindKept(s.Schema, lang.Reference{Database: s.Schema.Values, Name: name})
		if !ok {
			return 0, false
		}

		tree, statement, err := s.FindStatement(mods, winner.Site)
		if err != nil || tree.Statements[statement].IsBlock() {
			return 0, false
		}

		value := tree.Statements[statement].Value
		if number, ok := tree.ResolveNumber(value); ok {
			return number, true
		}

		name = tree.Unquoted(value)
	}

	return 0, false
}

// FindPicture returns the file of the picture a definition shows, and
// whether the game tints it in the color of the text beside it. An event
// shows the file it names, else the one its game's first chain leads to. Any
// other definition shows what the first of its database's picture rows leads
// to. One with none shows the picture of an earlier level of a building, or
// of the definition its picture's name names. It returns "" for a
// definition with no picture.
func (s *Session) FindPicture(mods *index.Index, definition index.Site) (string, bool) {
	if mods.ToReference(definition).Database == s.Schema.Events {
		return s.findEventPicture(mods, definition), false
	}

	seen := map[index.Site]bool{}
	for !seen[definition] {
		seen[definition] = true
		if file, silhouette := s.findRowArt(mods, definition, lang.ArtPicture); file != "" {
			return file, silhouette
		}

		definition = s.findPictureSource(mods, definition)
	}

	return "", false
}

// findPictureSource returns the definition whose picture a definition with
// none of its own shows: a building's earlier level, else the definition its
// picture's name names where no icon folder has the name, as EU5's
// production methods write icon = stone for the good. It returns the
// definition itself where there is neither.
func (s *Session) findPictureSource(mods *index.Index, definition index.Site) index.Site {
	for _, link := range mods.ListLinks(s.Schema, definition, index.RelationLevel) {
		if link.Target == definition {
			return link.Source
		}
	}

	for _, name := range listNames(mods, mods.ListArt(definition, lang.ArtPicture), lang.File) {
		for _, database := range mods.ListDatabases(name) {
			if winner, ok := mods.FindKept(s.Schema, lang.Reference{Database: database, Name: name}); ok {
				return winner.Site
			}
		}
	}

	return definition
}

// FindPainting returns the file of the painting behind a definition's head.
// It returns "" for a definition with none.
func (s *Session) FindPainting(mods *index.Index, definition index.Site) string {
	file, _ := s.findRowArt(mods, definition, lang.ArtPainting)

	return file
}

// findRowArt returns the file the first of a database's picture rows for an
// art leads to, and whether the game tints it.
func (s *Session) findRowArt(mods *index.Index, definition index.Site, art lang.Art) (string, bool) {
	reference := mods.ToReference(definition)
	dialect := lang.LookupDialect(s.Game.ID)
	for _, row := range lang.DefinitionPictures {
		if row.Art() != art || !row.Holds(dialect, reference.Database) {
			continue
		}

		for _, path := range s.listRowPaths(mods, definition, row) {
			if file, ok := mods.FindIcon(s.Schema, reference.Database, path); ok {
				return file, row.Silhouette
			}
		}
	}

	return "", false
}

// listRowPaths returns the paths a picture row gives a definition: the files
// the scan marked as its art, which a key row reads, the file named after it,
// or the file named after the value of the row's field.
func (s *Session) listRowPaths(mods *index.Index, definition index.Site, row lang.PictureRow) []string {
	if row.Key != "" {
		return listNames(mods, mods.ListArt(definition, row.Art()), lang.File)
	}

	if row.Field == "" {
		return []string{strings.Replace(row.Pattern, "%s", mods.ToReference(definition).Name, 1)}
	}

	tree, statement, err := s.FindStatement(mods, definition)
	if err != nil {
		return nil
	}

	var paths []string
	for _, value := range listValues(tree, statement, row.Field) {
		paths = append(paths, strings.Replace(row.Pattern, "%s", value, 1))
	}

	return paths
}

// listNames returns the names that references give in a database, in their
// order.
func listNames(mods *index.Index, sites []index.Site, database string) []string {
	var names []string
	for _, site := range sites {
		if reference := mods.ToReference(site); reference.Database == database {
			names = append(names, reference.Name)
		}
	}

	return names
}

// findEventPicture returns the picture file an event shows: an image file it
// names, else the one the first of the game's chains leads to. A file that is
// no image, as a Vic3 .bk2, is none. The event's own keys come from the art
// the scan marked, so its file is not read.
func (s *Session) findEventPicture(mods *index.Index, event index.Site) string {
	marks := mods.ListArt(event, lang.ArtPicture)
	for _, path := range listNames(mods, marks, lang.File) {
		if file, ok := mods.ResolveTexture(path); ok && texture.IsImage(file) {
			return file
		}
	}

	for _, chain := range lang.LookupDialect(s.Game.ID).Events.Picture.Chains {
		step := chain.Steps[0]
		names := listNames(mods, marks, cmp.Or(step.Names, step.Database))
		if target, ok := s.findStepTarget(mods, step, names); ok {
			if file := s.followChain(mods, chain, target); file != "" {
				return file
			}
		}
	}

	return ""
}

// followChain returns the picture file a chain leads to from the definition
// its first step found, step by step, "" where a step finds no definition.
// Where the last definition names no image, it goes on to the one its
// fallback key names.
func (s *Session) followChain(mods *index.Index, chain lang.PictureChain, target index.Site) string {
	tree, statement, err := s.FindStatement(mods, target)
	if err != nil {
		return ""
	}

	database := chain.Steps[0].Database
	for _, step := range chain.Steps[1:] {
		next, ok := s.findStepTarget(mods, step, listValues(tree, statement, step.Key))
		if !ok {
			return ""
		}

		if tree, statement, err = s.FindStatement(mods, next); err != nil {
			return ""
		}

		database = step.Database
	}

	for range maxValueDepth {
		file := resolveImage(mods, tree, statement, chain.FileKey)
		names := listValues(tree, statement, chain.Fallback)
		if file != "" || chain.Fallback == "" || len(names) == 0 {
			return file
		}

		winner, ok := mods.FindKept(s.Schema, lang.Reference{Database: database, Name: names[0]})
		if !ok {
			return ""
		}

		if tree, statement, err = s.FindStatement(mods, winner.Site); err != nil {
			return ""
		}
	}

	return ""
}

// findStepTarget returns the definition one step of a chain leads to: the
// one a value names, or where the values are names in a database of their
// own, the first definition of the step's database the game keeps that
// writes them all there. It returns false for no values and where no
// definition fits.
func (s *Session) findStepTarget(mods *index.Index, step lang.PictureStep, values []string) (index.Site, bool) {
	if len(values) == 0 {
		return index.Site{}, false
	}

	if step.Names == "" {
		winner, ok := mods.FindKept(s.Schema, lang.Reference{Database: step.Database, Name: values[0]})

		return winner.Site, ok
	}

	for _, site := range mods.ListDefinitions(step.Database) {
		written := listNames(mods, mods.ListReferences(site), step.Names)
		if slices.ContainsFunc(values, func(value string) bool { return !slices.Contains(written, value) }) {
			continue
		}

		if winner, ok := mods.FindKept(s.Schema, mods.ToReference(site)); ok && winner.Site == site {
			return site, true
		}
	}

	return index.Site{}, false
}

// resolveImage returns the image file the value under a key path names. It
// returns "" where no value is written, where the game reads no such file,
// and for a file that is no image.
func resolveImage(mods *index.Index, tree *jomini.Tree, statement int32, keyPath string) string {
	values := listValues(tree, statement, keyPath)
	if len(values) == 0 {
		return ""
	}

	file, ok := mods.ResolveTexture(values[0])
	if !ok || !texture.IsImage(file) {
		return ""
	}

	return file
}

// listValues returns the values a key path leads to below a statement, the
// path's keys joined by slashes. Each key but the last names a block. Of
// several blocks of one key, key[field=value] takes the one whose field has
// that value; otherwise the first with no trigger is read, else the first.
// A last key that is a block gives the values written in it. An empty path
// gives none.
func listValues(tree *jomini.Tree, statement int32, keyPath string) []string {
	if keyPath == "" {
		return nil
	}

	keys := strings.Split(keyPath, "/")
	for _, key := range keys[:len(keys)-1] {
		block, ok := pickBlock(tree, statement, key)
		if !ok {
			return nil
		}

		statement = block
	}

	var values []string
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		switch {
		case tree.Text(current.Key) != keys[len(keys)-1]:
		case !current.IsBlock():
			values = append(values, tree.Unquoted(current.Value))
		default:
			for item := range tree.Children(child) {
				if !tree.Statements[item].IsBlock() {
					values = append(values, tree.Unquoted(tree.Statements[item].Value))
				}
			}
		}
	}

	return values
}

// pickBlock returns the block one key of a path names among a statement's
// children, as listValues says. It returns false if there is none.
func pickBlock(tree *jomini.Tree, statement int32, key string) (int32, bool) {
	name, filter, isFiltered := strings.Cut(strings.TrimSuffix(key, "]"), "[")
	field, wanted, _ := strings.Cut(filter, "=")

	first := int32(0)
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		if tree.Text(current.Key) != name || !current.IsBlock() {
			continue
		}

		written, _ := tree.FindChildValue(child, field)
		_, isConditional := tree.FindChild(child, lang.TriggerKey)
		switch {
		case isFiltered && written == wanted, !isFiltered && !isConditional:
			return child, true
		case !isFiltered && first == 0:
			first = child
		}
	}

	return first, first != 0
}
