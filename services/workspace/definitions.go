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

const (
	unshown           = "…"
	spaceCall         = "Nbsp"
	maxTextDepth      = 8
	maxJoinedTexts    = 3
	maxValueDepth     = 8
	iconEnding        = "Icon"
	customTextBlock   = "text"
	customTextKey     = "localization_key"
	modifierPrefix    = "prefix"
	modifierPrefixEnd = "_PREFIX"
)

var callTexts = map[string]string{
	"GetName":                     "",
	"GetTypeName":                 "",
	"Localize":                    "%s",
	"ShowSpecialStatusNamePlural": "%s_plural",
}

type shownArgument struct {
	Function string
	Games    []string
	Position int
}

var shownArguments = []shownArgument{
	{Function: "Concept", Position: 1},
	{Function: "Glossary", Games: []string{game.CK3}, Position: 0},
	{Function: "Glossary", Games: []string{game.Vic3}, Position: 1},
}

var levelTitles = []struct{ Database, Group, List string }{
	{Database: "power_bloc_principles", Group: "power_bloc_principle_groups", List: "levels"},
}

// PlainText strips localization markup and formats text as the single line a player reads.
func (w *Workspace) PlainText(text string) string {
	return strings.Join(strings.Fields(w.plainText(text, 0, nil, nil)), " ")
}

// FillText resolves key's localization entry as PlainText with values substituted for $KEY$ tokens.
func (w *Workspace) FillText(key string, values map[string]string) string {
	text, _, ok := w.LookupLocalization(key)
	if !ok {
		return ""
	}

	return strings.Join(strings.Fields(w.plainText(text, 0, nil, values)), " ")
}

func (w *Workspace) plainText(
	text string, depth int, customs []index.Site, values map[string]string,
) string {
	if depth > maxTextDepth {
		return unshown
	}

	var line strings.Builder
	formatEnd := 0
	for _, segment := range loc.Segments(text, 0) {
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
			piece := w.describeDataCall(segment.DataCall, depth, customs)
			if piece == unshown && segment.DataCall != nil {
				piece = describeFill(w.describeCallWords(segment.DataCall, depth))
			}

			line.WriteString(piece)

		case loc.MarkupKey:
			line.WriteString(w.plainKey(segment.Text, depth, customs, values))
		}
	}

	return line.String()
}

func (w *Workspace) plainKey(
	key string, depth int, customs []index.Site, values map[string]string,
) string {
	if value, ok := values[key]; ok {
		return value
	}

	entry, _, ok := w.LookupLocalization(key)
	if !ok {
		return describeFill(lang.ToPhrase(key))
	}

	return w.plainText(entry, depth+1, customs, nil)
}

func describeFill(words string) string {
	if words == "" {
		return unshown
	}

	return "[" + words + "]"
}

func (w *Workspace) describeDataCall(
	dataCall *jomini.DataCall, depth int, customs []index.Site,
) string {
	if dataCall == nil || len(dataCall.Steps) == 0 {
		return unshown
	}

	last := dataCall.Steps[len(dataCall.Steps)-1]
	function := lang.TrimEndings(last.Text)
	tmpl, isText := callTexts[function]
	_, isShow := lang.ParseShownType(function)
	isTitle := (isText && tmpl == "") || isShow
	isKey := tmpl != "" && len(last.Arguments) == 1 && last.Arguments[0].Quoted
	shown := slices.IndexFunc(shownArguments, func(row shownArgument) bool {
		return row.Function == function && (len(row.Games) == 0 || slices.Contains(row.Games, w.Game.ID))
	})
	switch {
	case function == spaceCall:
		return " "

	case shown >= 0 && len(last.Arguments) == 2:
		return w.plainText(last.Arguments[shownArguments[shown].Position].Text, depth+1, customs, nil)

	case strings.HasSuffix(function, iconEnding):
		return ""

	case isKey:
		if text, _, ok := w.LookupLocalization(strings.Replace(tmpl, "%s", last.Arguments[0].Text, 1)); ok {
			return w.plainText(text, depth+1, customs, nil)
		}

		return unshown
	}

	return w.describeReferencedCall(dataCall, last, isTitle, depth, customs)
}

func (w *Workspace) describeReferencedCall(
	dataCall *jomini.DataCall,
	last jomini.CallStep,
	isTitle bool,
	depth int,
	customs []index.Site,
) string {
	references := w.Schema.ListCallReferences(*dataCall, "")
	if len(dataCall.Steps) == 1 && len(last.Arguments) == 0 && w.Schema.Concepts != "" {
		references = append(references, lang.Reference{Database: w.Schema.Concepts, Name: last.Text})
	}

	for _, reference := range references {
		winner, ok := w.Index.FindKept(w.Schema, reference)
		switch {
		case !ok:

		case reference.Database == lang.CustomLocalizationDatabase:
			return w.describeCustom(winner.Site, depth, customs)

		case reference.Database == w.Schema.Concepts || isTitle:
			raw := w.lookupDefinitionLocalization(winner.Site, lang.TitleKey)
			title := w.plainText(raw, depth+1, customs, nil)
			// a concept that is only an icon has no words, a saved scope has no title
			if title != "" || reference.Database == w.Schema.Concepts {
				return title
			}
		}
	}

	var texts []string
	for _, argument := range last.Arguments {
		if text, _, ok := w.LookupLocalization(argument.Text); argument.Quoted && ok {
			texts = append(texts, strings.TrimSpace(w.plainText(text, depth+1, customs, nil)))
		}
	}

	if len(texts) > 0 {
		return lang.JoinList(texts, "or")
	}

	return unshown
}

// ExplainDataCall describes in plain words what dataCall inserts into a localization text.
func (w *Workspace) ExplainDataCall(dataCall *jomini.DataCall) string {
	if dataCall == nil || len(dataCall.Steps) == 0 {
		return ""
	}

	known := strings.TrimSpace(w.describeDataCall(dataCall, 0, nil))
	if !strings.Contains(known, unshown) {
		return known
	}

	return w.describeCallWords(dataCall, 0)
}

func (w *Workspace) describeCallWords(dataCall *jomini.DataCall, depth int) string {
	last := dataCall.Steps[len(dataCall.Steps)-1]
	function := lang.DropGetter(lang.TrimEndings(last.Text))
	parts := strings.Fields(lang.ToPhrase(function))
	gendered := 0
	for gendered < len(parts) && slices.Contains(lang.Gendered, parts[gendered]) {
		gendered++
	}

	if gendered >= 2 {
		return strings.Join(parts[:gendered], "/")
	}

	owner, position := w.findCallOwner(dataCall, depth)
	if owner == "" {
		return strings.Join(parts, " ")
	}

	var words []string
	for _, step := range dataCall.Steps[position+1:] {
		words = append(words, lang.ToPhrase(lang.DropGetter(lang.TrimEndings(step.Text))))
	}

	if len(words) == 0 {
		return owner
	}

	return owner + "'s " + strings.Join(words, " ")
}

func (w *Workspace) findCallOwner(dataCall *jomini.DataCall, depth int) (string, int) {
	for position, step := range dataCall.Steps {
		quoted := slices.IndexFunc(step.Arguments, func(argument jomini.Argument) bool {
			return argument.Quoted
		})
		if quoted < 0 {
			continue
		}

		argText := step.Arguments[quoted].Text
		for _, reference := range w.Schema.ListCallReferences(*dataCall, "") {
			winner, ok := w.Index.FindKept(w.Schema, reference)
			if ok && reference.Name == argText {
				raw := w.lookupDefinitionLocalization(winner.Site, lang.TitleKey)
				if title := strings.TrimSpace(w.plainText(raw, depth+1, nil, nil)); title != "" {
					return title, position
				}
			}
		}

		return lang.ToPhrase(argText), position
	}

	if scope := dataCall.Steps[0].Text; len(dataCall.Steps) > 1 && scope == strings.ToLower(scope) {
		return lang.ToPhrase(scope), 0
	}

	return "", 0
}

func (w *Workspace) describeCustom(custom index.Site, depth int, customs []index.Site) string {
	tree, statement, err := w.FindStatement(custom)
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
		entry, _, ok := w.LookupLocalization(key)
		if tree.Text(tree.Statements[child].Key) != customTextBlock || !ok {
			continue
		}

		text := strings.TrimSpace(w.plainText(entry, depth+1, customs, nil))
		if text != "" && !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}

	return lang.JoinList(texts, "or")
}

func (w *Workspace) lookupDefinitionLocalization(site index.Site, role string) string {
	textKey, _ := w.Index.FindTextKey(site, role)

	return w.resolveLocalizationText(textKey, w.Index.ToReference(site), role)
}

// LookupStatementTitle returns the plain-text title of an unindexed statement defining reference.
func (w *Workspace) LookupStatementTitle(
	tree *jomini.Tree, statement int32, reference lang.Reference,
) string {
	textKey := ""
	if position, ok := lang.FindTextKey(tree, statement, lang.TitleKey); ok {
		textKey = tree.Unquoted(tree.Statements[position].Value)
	}

	return w.PlainText(w.resolveLocalizationText(textKey, reference, lang.TitleKey))
}

func (w *Workspace) resolveLocalizationText(
	textKey string, reference lang.Reference, role string,
) string {
	if textKey != "" {
		if text, _, ok := w.LookupLocalization(textKey); ok {
			return text
		}
	}

	builtKey, ok := w.FindBuiltKey(reference, role)
	if !ok {
		return ""
	}

	text, _, _ := w.LookupLocalization(builtKey)

	return text
}

// LookupTitle returns a definition's plain-text single-line title, or "" when none is written.
func (w *Workspace) LookupTitle(definition index.Site) string {
	title := w.PlainText(w.lookupDefinitionLocalization(definition, lang.TitleKey))
	if title == "" {
		title = w.findLevelTitle(w.Index.ToReference(definition))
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

// LookupDescription returns a definition's plain-text single-line description, or "".
func (w *Workspace) LookupDescription(definition index.Site) string {
	return w.PlainText(w.lookupDefinitionLocalization(definition, lang.DescriptionKey))
}

func (w *Workspace) findLevelTitle(reference lang.Reference) string {
	for _, row := range levelTitles {
		if row.Database != reference.Database {
			continue
		}

		for _, group := range w.Index.ListKept(w.Schema, row.Group) {
			tree, statement, err := w.FindStatement(group.Site)
			if err != nil {
				continue
			}

			listStmt, ok := tree.FindChild(statement, row.List)
			if !ok {
				continue
			}

			levelStmts := slices.Collect(tree.Children(listStmt))
			position := slices.IndexFunc(levelStmts, func(levelStmt int32) bool {
				return tree.Unquoted(tree.Statements[levelStmt].Value) == reference.Name
			})
			if title := w.LookupTitle(group.Site); position >= 0 && title != "" {
				return title + " " + lang.ToRoman(position+1)
			}
		}
	}

	return ""
}

// LookupModifierTitle returns a modifier's localized single-line title, or "".
func (w *Workspace) LookupModifierTitle(key string) string {
	reference := lang.Reference{Database: w.Schema.ModifierDatabase(), Name: key}
	if winner, ok := w.Index.FindKept(w.Schema, reference); ok {
		if tree, statement, err := w.FindStatement(winner.Site); err == nil {
			prefix, _ := tree.FindChildValue(statement, modifierPrefix)
			raw, _, _ := w.LookupLocalization(strings.TrimSuffix(prefix, modifierPrefixEnd))
			if title := w.PlainText(raw); title != "" {
				return title
			}
		}
	}

	return w.PlainText(w.resolveLocalizationText("", reference, lang.TitleKey))
}

// ResolveScriptValue resolves a scalar script_values definition through chained value aliases.
func (w *Workspace) ResolveScriptValue(name string) (float64, bool) {
	for range maxValueDepth {
		winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: w.Schema.Values, Name: name})
		if !ok {
			return 0, false
		}

		tree, statement, err := w.FindStatement(winner.Site)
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

// FindPicture returns the image path shown for definition and whether it is drawn as a silhouette.
func (w *Workspace) FindPicture(definition index.Site) (string, bool) {
	if w.Index.ToReference(definition).Database == w.Schema.Events {
		return w.findEventPicture(definition), false
	}

	seen := map[index.Site]bool{}
	for !seen[definition] {
		seen[definition] = true
		if file, silhouette := w.findRowPicture(definition, lang.PictureIcon); file != "" {
			return file, silhouette
		}

		definition = w.findPictureSource(definition)
	}

	return "", false
}

func (w *Workspace) findPictureSource(definition index.Site) index.Site {
	for _, relation := range w.Index.ListRelations(w.Schema, definition, index.RelationLevel) {
		if relation.Target == definition {
			return relation.Source
		}
	}

	for _, name := range w.listNames(w.Index.ListPictures(definition, lang.PictureIcon), lang.FilesDatabase) {
		for _, database := range w.Index.ListDatabases(name) {
			winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: database, Name: name})
			if ok {
				return winner.Site
			}
		}
	}

	return definition
}

// FindPainting returns the background painting image path behind definition, or "".
func (w *Workspace) FindPainting(definition index.Site) string {
	file, _ := w.findRowPicture(definition, lang.PicturePainting)

	return file
}

func (w *Workspace) findRowPicture(
	definition index.Site, pictureKind lang.PictureKind,
) (string, bool) {
	reference := w.Index.ToReference(definition)
	for _, row := range w.Schema.Pictures {
		if row.Kind() != pictureKind || !row.Holds(reference.Database) {
			continue
		}

		for _, rowPath := range w.listRowPaths(definition, row) {
			if file, ok := w.Index.FindIcon(w.Schema, reference.Database, rowPath); ok {
				return file, row.Silhouette
			}
		}
	}

	return "", false
}

func (w *Workspace) listRowPaths(definition index.Site, row lang.PictureRow) []string {
	if row.Key != "" {
		names := w.listNames(w.Index.ListPictures(definition, row.Kind()), lang.FilesDatabase)
		if row.Folder == "" {
			return names
		}

		prefixed := make([]string, 0, len(names)*2)
		for _, name := range names {
			prefixed = append(prefixed, name, row.Folder+"/"+strings.TrimPrefix(name, "/"))
		}

		return prefixed
	}

	if row.Field == "" {
		if row.Template == "" {
			return nil
		}

		return []string{strings.Replace(row.Template, "%s", w.Index.ToReference(definition).Name, 1)}
	}

	tree, statement, err := w.FindStatement(definition)
	if err != nil {
		return nil
	}

	var paths []string
	for _, value := range listValues(tree, statement, row.Field) {
		paths = append(paths, strings.Replace(row.Template, "%s", value, 1))
	}

	return paths
}

func (w *Workspace) listNames(sites []index.Site, database string) []string {
	var names []string
	for _, site := range sites {
		if reference := w.Index.ToReference(site); reference.Database == database {
			names = append(names, reference.Name)
		}
	}

	return names
}

func (w *Workspace) findEventPicture(event index.Site) string {
	marks := w.Index.ListPictures(event, lang.PictureIcon)
	for _, path := range w.listNames(marks, lang.FilesDatabase) {
		if file, ok := w.Index.ResolveTexture(path); ok && texture.IsImage(file) {
			return file
		}
	}

	for _, chain := range w.Game.EventPainting.Chains {
		if len(chain.Steps) == 0 {
			continue
		}

		step := chain.Steps[0]
		names := w.listNames(marks, cmp.Or(step.Names, step.Database))
		if target, ok := w.findStepTarget(step, names); ok {
			if file := w.followPaintingChain(chain, target); file != "" {
				return file
			}
		}
	}

	return ""
}

func (w *Workspace) followPaintingChain(chain game.PaintingChain, target index.Site) string {
	tree, statement, err := w.FindStatement(target)
	if err != nil {
		return ""
	}

	database := chain.Steps[0].Database
	for _, step := range chain.Steps[1:] {
		next, ok := w.findStepTarget(step, listValues(tree, statement, step.Key))
		if !ok {
			return ""
		}

		if tree, statement, err = w.FindStatement(next); err != nil {
			return ""
		}

		database = step.Database
	}

	fileKey := cmp.Or(chain.FileKey, w.Game.EventPainting.FileKey)
	for range maxValueDepth {
		file := w.resolveImage(tree, statement, fileKey)
		names := listValues(tree, statement, chain.Fallback)
		if file != "" || chain.Fallback == "" || len(names) == 0 {
			return file
		}

		winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: database, Name: names[0]})
		if !ok {
			return ""
		}

		if tree, statement, err = w.FindStatement(winner.Site); err != nil {
			return ""
		}
	}

	return ""
}

func (w *Workspace) findStepTarget(step game.PaintingStep, values []string) (index.Site, bool) {
	if len(values) == 0 {
		return index.Site{}, false
	}

	if step.Names == "" {
		winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: step.Database, Name: values[0]})

		return winner.Site, ok
	}

	for _, site := range w.Index.ListDefinitions(step.Database) {
		written := w.listNames(w.Index.ListReferences(site), step.Names)
		lacksAny := slices.ContainsFunc(values, func(value string) bool {
			return !slices.Contains(written, value)
		})
		if lacksAny {
			continue
		}

		if winner, ok := w.Index.FindKept(w.Schema, w.Index.ToReference(site)); ok && winner.Site == site {
			return site, true
		}
	}

	return index.Site{}, false
}

func (w *Workspace) resolveImage(tree *jomini.Tree, statement int32, keyPath string) string {
	values := listValues(tree, statement, keyPath)
	if len(values) == 0 {
		return ""
	}

	file, ok := w.Index.ResolveTexture(values[0])
	if !ok || !texture.IsImage(file) {
		return ""
	}

	return file
}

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
	lastKey := keys[len(keys)-1]
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		switch {
		case tree.Text(current.Key) != lastKey:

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
