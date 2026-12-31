package editor

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// HoverCard holds the explanation, metadata, definition sites and patch history shown for a word.
type HoverCard struct {
	Title       string           `json:"title"`
	Kind        string           `json:"kind"`
	Description string           `json:"description,omitempty"`
	Quote       string           `json:"quote,omitempty"`
	Comment     string           `json:"comment,omitempty"`
	Rows        []HoverCardRow   `json:"rows,omitempty"`
	Lexicon     lang.SymbolKind  `json:"lexicon,omitempty"`
	Stale       bool             `json:"stale,omitempty"`
	Inferred    bool             `json:"inferred"`
	Color       string           `json:"color,omitempty"`
	Picture     string           `json:"picture,omitempty"`
	Silhouette  bool             `json:"silhouette,omitempty"`
	Node        string           `json:"node,omitempty"`
	Sites       []workspace.Site `json:"sites,omitempty"`
	History     []HoverCardRow   `json:"history,omitempty"`
	Range       jomini.Range     `json:"range"`
	Category    lang.Category    `json:"category,omitempty"`
}

// HoverCardRow is one labeled fact line inside a HoverCard.
type HoverCardRow struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type cursor struct {
	tree      *jomini.Tree
	offset    int
	statement int32
	record    *lang.Record
}

const (
	factCallee      = "given-to"
	factRequirement = "needed"
	factScopes      = "scopes"
	factTakes       = "takes"
	factReturns     = "returns"
	factTarget      = "leads-to"
	factBlock       = "block"
	factDate        = "date"
	factNumber      = "number"
	factWeight      = "weight"
	factImage       = "image"
)

var factOrder = []string{
	factCallee,
	factRequirement,
	factScopes,
	factTakes,
	factReturns,
	factTarget,
	factBlock,
	factDate,
	factNumber,
	factWeight,
	factImage,
}

func hoverFactLabel(key string) string {
	if row, ok := facts.LookupLabel("hover_card_fact." + key); ok && row.Label != "" {
		return row.Label
	}

	return key
}

// Hover returns the HoverCard for the word at 1-based line and UTF-16 column, or nil on blank
// space.
func (s *Service) Hover(filePath string, line, column int) (*HoverCard, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	place := ws.Locate(filePath)
	offset := jomini.ToOffset(tree.Src, tree.Lines, line, column)
	if place.Format == game.FormatDescriptor {
		var hoverCard *HoverCard
		if span, description, ok := game.FindDescriptorKey(ws.Game, tree.Src, offset); ok {
			hoverCard = &HoverCard{
				Title:       tree.Src[span.Start:span.End],
				Kind:        lang.TermLabel("descriptor_key"),
				Description: description,
				Range:       jomini.ToRange(tree.Src, tree.Lines, span),
			}
		}

		return hoverCard, nil
	}

	if place.Format != game.FormatLocalization {
		hoverCard := s.describeHit(ws, place, findCursor(document, offset))

		return colorHoverCard(document, hoverCard), nil
	}

	hoverCard, reference := describeLocalization(ws, document, offset)
	if hoverCard != nil && reference.Name != "" {
		describeDefinitions(hoverCard, ws, place, reference)
	}

	return colorHoverCard(document, hoverCard), nil
}

func findCursor(document lang.Document, offset int) cursor {
	found := cursor{tree: document.Tree, offset: offset, record: &lang.Record{}}
	if document.Records != nil {
		found.statement = document.Tree.FindStatement(offset)
		found.record = &document.Records[found.statement]
	}

	return found
}

func (s *Service) describeHit(
	ws *workspace.Workspace,
	place workspace.Place,
	cursor cursor,
) *HoverCard {
	span, reference := findHit(cursor)
	if span.IsEmpty() {
		return nil
	}

	tree, record := cursor.tree, cursor.record
	reference = resolveHit(ws.Schema, ws.Index, place, reference, record.References)
	hoverCard := &HoverCard{
		Title: tree.Unquoted(span),
		Range: jomini.ToRange(tree.Src, tree.Lines, span),
	}

	hitsKey := tree.Statements[cursor.statement].Key.Contains(cursor.offset)
	switch {
	case record.Category.IsConstruct() && hitsKey:
		describeConstruct(hoverCard, cursor)

	case findLexiconDatabase(reference.Database).ID != "":
		declared := cmp.Or(ws.Schema.LookupSymbol(reference.Database, reference.Name), record.Symbol)
		describeDumpSymbol(hoverCard, ws.Schema, cursor, span, declared)
		hoverCard.Stale = ws.Schema.Dumps.Stale

	case reference.Name != "":
		describeDefinitions(hoverCard, ws, place, reference)
		describeImage(hoverCard, ws, record.Database, reference)
		if reference.Database == lang.ConstantsDatabase {
			hoverCard.addNumber(tree.ResolveNumber(reference.Span))
		}

	case tree.Statements[cursor.statement].Value.Contains(cursor.offset):
		s.describeScalarValue(hoverCard, ws, place, cursor)

	default:
		describeKeySymbol(hoverCard, ws, cursor, span)
	}

	if color, ok := jomini.ToColor(tree, cursor.statement); ok {
		hoverCard.Color = color.ToCSS()
	}

	if hoverCard.Kind == "" && len(hoverCard.Rows) == 0 && hoverCard.Color == "" {
		return nil
	}

	describeBlock(hoverCard, cursor, span)

	return hoverCard
}

func (s *Service) describeScalarValue(
	hoverCard *HoverCard,
	ws *workspace.Workspace,
	place workspace.Place,
	cursor cursor,
) {
	describeValue(hoverCard, ws, cursor)
	if date, ok := findDate(cursor.tree, cursor.statement, cursor.record); ok {
		mod, _ := s.Workspace.LookupMod(place.Origin)
		hoverCard.add(factDate, describeDate(mod.Calendar, date))
	}
}

func describeKeySymbol(
	hoverCard *HoverCard,
	ws *workspace.Workspace,
	cursor cursor,
	span jomini.Span,
) {
	record := cursor.record
	switch {
	case record.Category.IsSymbol() || record.Category == lang.CategoryEventTarget:
		describeDumpSymbol(hoverCard, ws.Schema, cursor, span, record.Symbol)
		hoverCard.Stale = ws.Schema.Dumps.Stale

	case record.Category == lang.CategoryField ||
		record.Category == lang.CategoryArgument ||
		record.Category == lang.CategoryModifier:
		describeField(hoverCard, ws, cursor)
		hoverCard.Stale = ws.Schema.Dumps.Stale
		if record.Category == lang.CategoryModifier || ws.Schema.DeclaresModifier(hoverCard.Title) {
			hoverCard.Quote = ws.LookupModifierTitle(hoverCard.Title)
		}

	case record.Category == lang.CategoryParameter:
		hoverCard.Kind = lang.TermLabel(string(lang.CategoryParameter))
	}
}

func findHit(cursor cursor) (jomini.Span, lang.Reference) {
	if cursor.statement == 0 {
		return jomini.Span{}, lang.Reference{}
	}

	record, offset := cursor.record, cursor.offset
	current := cursor.tree.Statements[cursor.statement]
	if definition := record.Definition; definition != nil && definition.Span.Contains(offset) {
		return definition.Span, definition.ToReference()
	}

	step := findChainStep(cursor)
	for _, reference := range record.References {
		isNamed := step.Name.Contains(reference.Span.Start) && offset < reference.Span.Start
		if reference.Span.Contains(offset) || isNamed {
			return reference.Span, reference
		}
	}

	switch {
	case current.Value.Contains(offset):
		return current.Value, lang.Reference{}

	case current.Key.Contains(offset) && record.Category == lang.CategoryEventTarget:
		return step.Span, lang.Reference{}

	case current.Key.Contains(offset):
		return current.Key, lang.Reference{}

	case current.Key.IsEmpty() && current.Tag.Contains(offset):
		return current.Tag, lang.Reference{}
	}

	return jomini.Span{}, lang.Reference{}
}

func findChainStep(cursor cursor) jomini.Step {
	current := cursor.tree.Statements[cursor.statement]
	for _, span := range []jomini.Span{current.Key, cursor.tree.UnquotedSpan(current.Value)} {
		for _, step := range jomini.Steps(cursor.tree.Text(span), span.Start) {
			if step.Span.Contains(cursor.offset) {
				return step
			}
		}
	}

	return jomini.Step{}
}

// Breadcrumb is the definition or one of the blocks that the caret is in.
type Breadcrumb struct {
	Key string `json:"key"`

	// Title is a definition's title as the game shows it, or "".
	Title string `json:"title"`
	Line  int    `json:"line"`
}

// DescribeCaret returns the definition around 1-based line and column and the blocks in it down to
// the caret, or none outside a definition.
func (s *Service) DescribeCaret(filePath string, line, column int) ([]Breadcrumb, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	var crumbs []Breadcrumb
	tree := document.Tree
	cursor := findCursor(document, jomini.ToOffset(tree.Src, tree.Lines, line, column))
	statement := cursor.statement
	for record := cursor.record; record != nil; record = record.Parent {
		current := tree.Statements[statement]
		crumb := Breadcrumb{
			Key:  tree.Unquoted(current.Key),
			Line: jomini.ToRange(tree.Src, tree.Lines, current.Span).StartLine,
		}
		if record.Defines && record.Category == lang.CategoryDefinition {
			reference := record.Definition.ToReference()
			crumb.Key = reference.Name
			crumb.Title = ws.LookupStatementTitle(tree, statement, reference)
			crumbs = append(crumbs, crumb)
			slices.Reverse(crumbs)

			return crumbs, nil
		}

		if !current.Key.IsEmpty() && current.Block.Contains(cursor.offset) {
			crumbs = append(crumbs, crumb)
		}

		statement = current.Parent
	}

	return nil, nil
}

func listSites(
	ws *workspace.Workspace,
	place workspace.Place,
	reference lang.Reference,
) ([]index.Site, *index.Winner) {
	resolved := ws.Index.ResolveLocal(ws.Schema, reference, place.Position)
	sites := dropOtherLanguages(ws, place, resolved)
	var (
		winner index.Winner
		ok     bool
	)
	switch reference.Database {
	case lang.LocalizationDatabase:
		_, winner, ok = ws.LookupLocalization(reference.Name)

	default:
		winner, ok = ws.Index.FindKeptLocal(ws.Schema, reference, place.Position)
	}

	if !ok {
		return sites, nil
	}

	var kept, others []index.Site
	for _, site := range sites {
		if ws.Index.ResolveSite(winner, site).Kept {
			kept = append(kept, site)
		} else {
			others = append(others, site)
		}
	}

	return slices.Concat(kept, others), &winner
}

func dropOtherLanguages(
	ws *workspace.Workspace,
	place workspace.Place,
	sites []index.Site,
) []index.Site {
	ordered := slices.Concat([]string{loc.FindSuffixLanguage(place.Path)}, ws.Languages())
	for _, language := range ordered {
		hasEntry := slices.ContainsFunc(sites, func(site index.Site) bool {
			return ws.Index.Occurrence(site).Role == index.RoleLocalizes &&
				ws.Index.Language(site) == language
		})
		if language == "" || !hasEntry {
			continue
		}

		return slices.DeleteFunc(slices.Clone(sites), func(site index.Site) bool {
			return ws.Index.File(site).Format == game.FormatLocalization &&
				ws.Index.Language(site) != language
		})
	}

	return sites
}

func describeConstruct(hoverCard *HoverCard, cursor cursor) {
	construct := cursor.record.Construct
	if construct == nil {
		return
	}

	hoverCard.Kind = lang.TermLabel(string(construct.Kind))
	hoverCard.Description = construct.Description
	if cursor.record.Field != nil && cursor.record.Field.Weighted {
		hoverCard.add(factWeight, describeWeight(cursor.tree, cursor.statement))
	}
}

func describeWeight(tree *jomini.Tree, statement int32) string {
	own, sum := 0.0, 0.0
	for sibling := range tree.Children(tree.Statements[statement].Parent) {
		number, ok := tree.ResolveNumber(tree.Statements[sibling].Key)
		if !ok {
			continue
		}

		sum += number
		if sibling == statement {
			own = number
		}
	}

	pct := math.Round(own * 100 / sum)
	if sum == 0 || pct == 0 {
		return ""
	}

	row, _ := facts.LookupLabel("hover_card_fact." + factWeight)

	return facts.FormatSentence(row.Description, fmt.Sprintf("%.0f", pct))
}

func findLexiconDatabase(database string) LexiconDatabase {
	position := slices.IndexFunc(lexiconDatabases, func(entry LexiconDatabase) bool {
		return entry.Database != "" && entry.Database == database
	})
	if position < 0 {
		return LexiconDatabase{}
	}

	return lexiconDatabases[position]
}

func describeDumpSymbol(
	hoverCard *HoverCard,
	schema *lang.Schema,
	cursor cursor,
	span jomini.Span,
	sym *lang.Symbol,
) {
	if sym == nil {
		return
	}

	describeSymbolFacts(hoverCard, schema, findLexiconDatabase(sym.Database), sym)
	current := cursor.tree.Statements[cursor.statement]
	if current.IsBlock() || span.End != current.Key.End {
		if sym.Target != "" {
			hoverCard.add(factTarget, lang.WithArticle(lang.ToPhrase(sym.Target)))
		}

		return
	}

	var argsField *lang.Spec
	if cursor.record.Parent != nil {
		argsField = cursor.record.Parent.FindArguments(sym)
	}

	if !describeTakes(hoverCard, schema, argsField) && sym.Target != "" {
		hoverCard.add(
			factTakes,
			schema.DescribeExpected(&lang.Spec{
				ValueKind: lang.ValueScope,
				Scopes:    []string{sym.Target},
			}),
		)
	}
}

func describeSymbolFacts(
	hoverCard *HoverCard,
	schema *lang.Schema,
	lexDB LexiconDatabase,
	sym *lang.Symbol,
) {
	hoverCard.Kind = describeTerm(schema, lexDB, sym)
	hoverCard.Lexicon = lexDB.ID
	hoverCard.Description = sym.Description
	if !slices.Contains(lang.SymbolDatabases, sym.Database) {
		return
	}

	scopes := make([]string, len(sym.Scopes))
	for position, scope := range sym.Scopes {
		scopes[position] = lang.ToPhrase(scope)
	}

	hoverCard.add(factScopes, cmp.Or(lang.JoinList(scopes, "or"), "The game does not say"))
}

// describeTerm returns the term of sym, a symbol of lexDB: "conditional" for if, "effect" for
// add_gold, "iterator · effect" for every_vassal.
func describeTerm(schema *lang.Schema, lexDB LexiconDatabase, sym *lang.Symbol) string {
	position := slices.IndexFunc(schema.Constructs, func(construct *lang.Symbol) bool {
		return !construct.Plain && strings.EqualFold(construct.Key, sym.Key)
	})
	term := lang.TermLabel(string(lexDB.ID))
	switch {
	case !slices.Contains(lang.EffectTriggerDatabases, sym.Database):
		return term

	case position >= 0:
		return lang.TermLabel(string(schema.Constructs[position].Kind))

	case schema.IsIterator(sym):
		return lang.TermLabel(string(lang.SymbolIterator)) + " · " + term
	}

	return term
}

func describeTakes(hoverCard *HoverCard, schema *lang.Schema, field *lang.Spec) bool {
	if !field.HasValue() || field.Source.Kind == 0 {
		return false
	}

	takes := schema.DescribeExpected(field)
	if field.TakesScriptValues {
		takes += ", or a script value"
	}

	hoverCard.add(factTakes, takes)
	hoverCard.Inferred = field.Source.Kind >= facts.SourceCounted

	return true
}

func describeReturns(shape lang.Shape) string {
	var kind lang.ValueKind
	switch shape {
	case lang.ShapeTriggers:
		kind = lang.ValueBool
	case lang.ShapeFormula, lang.ShapeWeight:
		kind = lang.ValueNumber
	default:
		return ""
	}

	if row, ok := facts.LookupLabel("value." + string(kind)); ok {
		return row.Label
	}

	return ""
}

func describeDefinitions(
	hoverCard *HoverCard,
	ws *workspace.Workspace,
	place workspace.Place,
	reference lang.Reference,
) {
	sites, winner := listSites(ws, place, reference)
	if reference.Database == lang.LocalizationDatabase {
		text, _, _ := ws.LookupLocalization(reference.Name)
		hoverCard.Kind = lang.TermLabel("localization_key")
		hoverCard.Quote = text
		hoverCard.Sites = workspace.ResolveSites(ws, ws.Index, sites, winner)

		return
	}

	entries := listOwnEntries(ws.Index, sites)
	hoverCard.Kind = ws.Schema.DescribeDefinition(reference.Database, false)
	if noun, _, ok := ws.Schema.DescribeCall(reference, hoverCard.Title); ok && len(sites) == 0 {
		hoverCard.Kind = noun
	}

	hoverCard.Sites = workspace.ResolveSites(ws, ws.Index, entries, winner)
	hoverCard.Color = findDefinedColor(ws, winner)
	if winner != nil {
		hoverCard.Picture, hoverCard.Silhouette = ws.FindPicture(winner.Site)
	}

	if slices.Contains(ws.Schema.FireDatabases, reference.Database) ||
		slices.Contains(ws.Game.AlmanacKinds, ws.Schema.LookupKind(reference.Database)) {
		hoverCard.Node = reference.ToID()
	}

	if database := ws.Schema.Databases[reference.Database]; database != nil {
		if database.Field != nil {
			hoverCard.add(factReturns, describeReturns(database.Field.Shape))
		}

		if len(sites) > 0 {
			hoverCard.Lexicon = findLexiconDatabase(callableDumpDatabase(database)).ID
		}
	}

	if len(entries) > 0 {
		describeEntry(hoverCard, ws, entries[0])
	}
}

func listOwnEntries(modIndex *index.Index, sites []index.Site) []index.Site {
	return slices.DeleteFunc(slices.Clone(sites), func(site index.Site) bool {
		return !modIndex.Occurrence(site).Own
	})
}

func findDefinedColor(ws *workspace.Workspace, winner *index.Winner) string {
	if winner == nil {
		return ""
	}

	tree, statement, err := ws.FindStatement(winner.Site)
	if err != nil {
		return ""
	}

	if color, ok := jomini.ToColor(tree, statement); ok {
		return color.ToCSS()
	}

	return ""
}

func describeImage(
	hoverCard *HoverCard,
	ws *workspace.Workspace,
	database string,
	reference lang.Reference,
) {
	if reference.Database != lang.FilesDatabase {
		return
	}

	imagePath, ok := ws.Index.FindIcon(ws.Schema, database, reference.Name)
	if !ok {
		return
	}

	header, err := texture.ReadHeader(imagePath)
	if err != nil {
		return
	}

	imageFacts := []string{fmt.Sprintf("%d×%d %s", header.Width, header.Height, header.Format)}
	if header.PixelFormat != "" {
		imageFacts = append(imageFacts, header.PixelFormat)
	}

	if header.Mipmaps > 1 {
		imageFacts = append(imageFacts, fmt.Sprintf("%d mip levels", header.Mipmaps))
	}

	hoverCard.Picture = imagePath
	hoverCard.add(factImage, strings.Join(imageFacts, ", "))
}

func describeEntry(hoverCard *HoverCard, ws *workspace.Workspace, site index.Site) {
	hoverCard.Quote = ws.LookupTitle(site)
	hoverCard.Description = ws.LookupDescription(site)
	tree, statement, err := ws.FindStatement(site)
	if err != nil {
		return
	}

	lines := strings.Split(tree.FindComment(statement), "\n")
	for position, line := range lines {
		lines[position] = strings.TrimSpace(strings.TrimLeft(line, "#"))
	}

	hoverCard.Comment = strings.Join(lines, "\n")
	database := ws.Schema.Databases[ws.Index.ToReference(site).Database]
	if database != nil && database.Parameters {
		hoverCard.add(factTakes, strings.Join(listDeclared(lang.ListParameters(tree, statement)), ", "))
	}

	if database != nil && (database.Name == ws.Schema.Values || database.Name == lang.DefinesDatabase) {
		hoverCard.addNumber(ws.ResolveNumber(tree, tree.Statements[statement].Value))
	}
}

func describeValue(hoverCard *HoverCard, ws *workspace.Workspace, cursor cursor) {
	switch cursor.record.ValueGroup {
	case lang.CategoryParameter:
		hoverCard.Kind = lang.TermLabel(string(lang.CategoryParameter))

	case lang.CategoryConstant, lang.CategoryExpression:
		hoverCard.Kind = lang.TermLabel(string(cursor.record.ValueGroup))
		value := cursor.tree.Statements[cursor.statement].Value
		hoverCard.addNumber(cursor.tree.ResolveNumber(value))

	case lang.CategoryDataCall:
		if cursor.record.DataCall != nil {
			describeFunction(
				hoverCard,
				ws,
				cursor.tree,
				*cursor.record.DataCall,
				cursor.record.DataContext,
				cursor.offset,
			)
		}

	case lang.CategoryValue:
		field := cursor.record.Field
		hoverCard.Kind = lang.TermLabel(string(lang.CategoryValue))
		if field != nil {
			hoverCard.Description = field.Description
			describeTakes(hoverCard, ws.Schema, field)
		}
	}
}

func describeFunction(
	hoverCard *HoverCard,
	ws *workspace.Workspace,
	tree *jomini.Tree,
	dataCall jomini.DataCall,
	dataContext string,
	offset int,
) bool {
	position := slices.IndexFunc(dataCall.Steps, func(step jomini.CallStep) bool {
		return step.Span.Contains(offset)
	})
	if position < 0 {
		nested, ok := findNestedDataCall(dataCall, offset)

		return ok && describeFunction(hoverCard, ws, tree, nested, "", offset)
	}

	step := dataCall.Steps[position]
	fn, _ := ws.Schema.FindFunction(dataCall, dataContext, position)
	describeFunctionFacts(hoverCard, fn)
	hoverCard.Title = step.Text
	hoverCard.Range = jomini.ToRange(tree.Src, tree.Lines, step.Span)

	return true
}

func describeFunctionFacts(hoverCard *HoverCard, fn lang.DataFunction) {
	hoverCard.Kind = lang.TermLabel(string(lang.SymbolDataFunction))
	hoverCard.Description = fn.Description
	hoverCard.add(factReturns, lang.ReturnType(fn))
}

func findNestedDataCall(dataCall jomini.DataCall, offset int) (jomini.DataCall, bool) {
	for _, step := range dataCall.Steps {
		for _, argument := range step.Arguments {
			if argument.DataCall != nil && argument.DataCall.Span.Contains(offset) {
				return *argument.DataCall, true
			}
		}
	}

	return jomini.DataCall{}, false
}

func findDate(tree *jomini.Tree, statement int32, record *lang.Record) (jomini.Date, bool) {
	if record.Field == nil || !record.Field.AcceptsValue(lang.ValueDate) {
		return jomini.Date{}, false
	}

	date, ok := jomini.ParseDate(tree.Unquoted(tree.Statements[statement].Value))

	return date, ok && date.IsValid()
}

func describeDate(calendar app.Calendar, date jomini.Date) string {
	var parts []string
	if date.Day > 0 {
		parts = append(parts, strconv.Itoa(date.Day))
	}

	if date.Month >= 1 && date.Month <= 12 {
		month := time.Month(date.Month).String()
		if len(calendar.Months) == 12 {
			month = calendar.Months[date.Month-1]
		}

		parts = append(parts, month)
	}

	parts = append(parts, strconv.Itoa(date.Year))
	latest, start := "", math.MinInt
	for _, era := range calendar.Eras {
		if era.Year <= date.Year && era.Year > start {
			latest, start = era.Name, era.Year
		}
	}

	parts = append(parts, latest)

	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
}

func describeField(hoverCard *HoverCard, ws *workspace.Workspace, cursor cursor) {
	tree, record := cursor.tree, cursor.record
	field := record.Field
	hoverCard.Kind = lang.TermLabel(string(record.Category))
	if field == nil {
		return
	}

	hoverCard.Description = field.Description
	switch field.Required {
	case lang.RequirementAlways:
		row, _ := facts.LookupLabel("hover_card_fact." + factRequirement)
		hoverCard.add(factRequirement, row.Description)

	case lang.RequirementConditional:
		hoverCard.add(factRequirement, string(field.Required))
	}

	_ = describeTakes(hoverCard, ws.Schema, field)
	hoverCard.Inferred = hoverCard.Inferred || field.Source.Kind >= facts.SourceCounted
	if field.Weighted {
		hoverCard.add(factWeight, describeWeight(tree, cursor.statement))
	}

	if record.Parent != nil && record.Parent.Callee != nil {
		callStmt := tree.Statements[cursor.statement].Parent
		hoverCard.Kind = lang.TermLabel(string(lang.CategoryParameter))
		hoverCard.add(factCallee, tree.Unquoted(tree.Statements[callStmt].Key))
	}
}

func describeBlock(hoverCard *HoverCard, cursor cursor, span jomini.Span) {
	current := cursor.tree.Statements[cursor.statement]
	if !current.IsBlock() || (current.Key.Contains(span.Start) && span.End < current.Key.End) {
		return
	}

	if row, ok := facts.LookupLabel("block." + string(cursor.record.Shape)); ok {
		hoverCard.add(factBlock, row.Label)
	}
}

func describeLocalization(
	ws *workspace.Workspace,
	document lang.Document,
	offset int,
) (*HoverCard, lang.Reference) {
	if document.Entries == nil {
		return nil, lang.Reference{}
	}

	tree, entries := document.Tree, document.Entries.Entries
	position := slices.IndexFunc(entries, func(entry loc.Entry) bool {
		return entry.Span.Contains(offset)
	})
	if position < 0 || position >= len(document.EntryRecords) {
		return nil, lang.Reference{}
	}

	record := &document.EntryRecords[position]
	references := slices.Concat([]lang.Reference{{
		Database: lang.LocalizationDatabase,
		Name:     record.Definition.Name,
		Span:     record.Definition.Span,
	}}, record.References)
	for _, reference := range references {
		if reference.Database != "" && reference.Span.Contains(offset) {
			hoverCard := &HoverCard{
				Title: reference.Name,
				Range: jomini.ToRange(tree.Src, tree.Lines, reference.Span),
			}

			return hoverCard, reference
		}
	}

	for _, segment := range entries[position].Segments {
		hoverCard := &HoverCard{}
		if segment.DataCall != nil &&
			segment.Span.Contains(offset) &&
			describeFunction(hoverCard, ws, tree, *segment.DataCall, "", offset) {
			return hoverCard, lang.Reference{}
		}
	}

	return nil, lang.Reference{}
}

func colorHoverCard(document lang.Document, hoverCard *HoverCard) *HoverCard {
	if hoverCard == nil {
		return nil
	}

	tree := document.Tree
	tokens := listTokens(document, jomini.ToSpan(tree.Src, tree.Lines, hoverCard.Range), true)
	first := slices.IndexFunc(tokens, func(current semanticToken) bool {
		return slices.Contains(legend, current.category)
	})
	if first >= 0 {
		hoverCard.Category = tokens[first].category
	}

	return hoverCard
}

func (c *HoverCard) add(factKey, text string) {
	if text == "" {
		return
	}

	label := hoverFactLabel(factKey)
	position, _ := slices.BinarySearchFunc(c.Rows, factKey, func(row HoverCardRow, target string) int {
		rowIdx := slices.IndexFunc(factOrder, func(k string) bool { return hoverFactLabel(k) == row.Label })

		return cmp.Compare(rowIdx, slices.Index(factOrder, target))
	})
	c.Rows = slices.Insert(c.Rows, position, HoverCardRow{Label: label, Text: text})
}

func (c *HoverCard) addNumber(number float64, isNumber bool) {
	if isNumber {
		c.add(factNumber, lang.DescribeExactNumber(number))
	}
}
