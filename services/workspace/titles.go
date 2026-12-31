package workspace

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/match"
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

// Titles returns every definition's title as LookupTitle gives it, without those that have none.
// They are worked out once for a snapshot, so callers share the map and only read it.
func (w *Workspace) Titles() map[index.Site]string {
	return w.titles()
}

func (w *Workspace) readTitles() map[index.Site]string {
	sites := w.Index.ListNamed(index.RoleDefines, func(string) int { return 0 })
	texts := make([]string, len(sites))
	workers := runtime.GOMAXPROCS(0)

	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for position := worker; position < len(sites); position += workers {
				texts[position] = w.LookupTitle(sites[position])
			}
		})
	}
	group.Wait()

	titles := make(map[index.Site]string)
	for position, title := range texts {
		if title != "" {
			titles[sites[position]] = title
		}
	}

	return titles
}

// RankSites returns up to limit of the sites whose title or key fits search: the best fit first,
// then a key equal to what was typed, then the mods' before the game's, then by title. Where titles
// is nil, sites are found by key alone.
func (w *Workspace) RankSites(
	sites []index.Site, titles map[index.Site]string, search string, limit int,
) []index.Site {
	typed, installCount := strings.TrimSpace(search), int32(len(w.Install.Files))
	rank := func(site index.Site) int {
		order := 0
		if !strings.EqualFold(w.Index.ToReference(site).Name, typed) {
			order = 2
		}

		if site.File < installCount {
			order++
		}

		return order
	}

	var buf [2]string
	listTexts := func(site index.Site) []string {
		key := w.Index.ToReference(site).Name
		buf[0], buf[1] = cmp.Or(titles[site], key), key

		return buf[:]
	}

	compare := func(first, second index.Site) int {
		if order := cmp.Compare(rank(first), rank(second)); order != 0 {
			return order
		}

		firstKey, secondKey := w.Index.ToReference(first).Name, w.Index.ToReference(second).Name

		return cmp.Or(
			strings.Compare(cmp.Or(titles[first], firstKey), cmp.Or(titles[second], secondKey)),
			strings.Compare(firstKey, secondKey),
			cmp.Compare(first.File, second.File),
			cmp.Compare(first.Occurrence, second.Occurrence),
		)
	}

	hits := match.List(match.ParseSearch(search), slices.Values(sites), listTexts, compare, limit)
	ranked := make([]index.Site, len(hits))
	for position, hit := range hits {
		ranked[position] = hit.Choice
	}

	return ranked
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

// ResolveNumber returns the number that value comes to in tree: the one it writes, or that of the
// constant, the script value or the define it names. A block that works out a number has none.
func (w *Workspace) ResolveNumber(tree *jomini.Tree, value jomini.Span) (float64, bool) {
	for range maxValueDepth {
		if number, ok := tree.ResolveNumber(value); ok {
			return number, true
		}

		reference := lang.Reference{Database: w.Schema.Values, Name: tree.Unquoted(value)}
		if define, ok := strings.CutPrefix(reference.Name, "define:"); ok {
			reference = lang.Reference{Database: lang.DefinesDatabase, Name: define}
		}

		winner, ok := w.Index.FindKept(w.Schema, reference)
		if !ok {
			return 0, false
		}

		definedIn, statement, err := w.FindStatement(winner.Site)
		if err != nil {
			return 0, false
		}

		tree, value = definedIn, definedIn.Statements[statement].Value
	}

	return 0, false
}

// LookupLocalization returns the winning localization text and Winner for key in w.Languages().
func (w *Workspace) LookupLocalization(key string) (string, index.Winner, bool) {
	winner, ok := w.Index.FindLocalization(w.Schema, key, w.Languages())
	if !ok {
		return "", index.Winner{}, false
	}

	return w.Index.Text(winner.Site), winner, true
}

// FindBuiltKey returns the first pattern-built localization key for reference and role (TitleKey
// or DescriptionKey) that has a text.
func (w *Workspace) FindBuiltKey(reference lang.Reference, role string) (string, bool) {
	for _, textKey := range w.Schema.ListTextKeys(reference, role) {
		if text, _, _ := w.LookupLocalization(textKey); text != "" {
			return textKey, true
		}
	}

	return "", false
}

// ExpandSegments expands nested $key$ references in text up to maxTextDepth.
func (w *Workspace) ExpandSegments(text string) []loc.Segment {
	return w.expandSegments(text, 0)
}

func (w *Workspace) expandSegments(text string, depth int) []loc.Segment {
	var expanded []loc.Segment
	for _, segment := range loc.Segments(text, 0) {
		switch {
		case segment.Markup == loc.MarkupCall && segment.Text == spaceCall:
			segment.Markup, segment.Text, segment.DataCall = loc.MarkupText, "\u00a0", nil

		case segment.Markup == loc.MarkupKey && depth < maxTextDepth:
			if nested, _, ok := w.LookupLocalization(segment.Text); ok {
				expanded = append(expanded, w.expandSegments(nested, depth+1)...)

				continue
			}
		}

		expanded = append(expanded, segment)
	}

	return expanded
}
