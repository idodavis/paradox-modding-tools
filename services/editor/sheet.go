package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unique"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/workspace"
)

// SheetOptions say which definitions a Sheet lists: those a file defines, or with no path, those
// of a database that the files of an origin define.
type SheetOptions struct {
	Path     string `json:"path"`
	Database string `json:"database"`
	Origin   string `json:"origin"`
}

// A Sheet is a table of definitions of one database. ListSheetRows gives its rows a page at a time.
type Sheet struct {
	// Database is the database of the rows, whose Count is how many rows there are. It has no key
	// where the file asked for defines nothing.
	Database ListedDatabase `json:"database"`

	// Columns are the fields the rows write in their own blocks, the most written first.
	Columns []SheetColumn `json:"columns"`

	// Headings are the headings of the file asked for, in the order written. A database's Sheet
	// has none.
	Headings []SheetHeading `json:"headings"`

	// CanEdit is whether the rows are in a mod of the user's own.
	CanEdit bool `json:"canEdit"`

	// FoundCount is how many findings the rows have, and FoundRowCount how many rows have one.
	FoundCount    int `json:"foundCount"`
	FoundRowCount int `json:"foundRowCount"`
}

// A SheetColumn is one field of a Sheet's rows.
type SheetColumn struct {
	Field string `json:"field"`

	// Label is the field's key in plain words, and Description what the schema says of it.
	Label       string `json:"label"`
	Description string `json:"description"`

	// Count is how many rows write the field. IsBlock is whether most of those write a block
	// there, which is changed in the script and not in a cell.
	Count   int  `json:"count"`
	IsBlock bool `json:"isBlock"`

	// Choices are the words the schema says the field takes one of.
	Choices []string `json:"choices"`
}

// A SheetHeading is a heading of a script file: a comment on a line of its own, outside every
// definition, that ends in a rule or that a rule stands on the line above or below. A rule is
// three or more of #, -, =, * or ~.
type SheetHeading struct {
	Title string `json:"title"`
	Line  int    `json:"line"`
}

// A SheetRow is one definition of a Sheet.
type SheetRow struct {
	// Defining is the occurrence that defines it, which BuildValues, BuildDeletion and BuildMove
	// name it by. Site is where its whole statement is written.
	Defining document.Occurrence `json:"defining"`
	Site     document.Site       `json:"site"`

	// Title is what a player reads of it, and Icon the path of its texture on disk.
	Title string `json:"title"`
	Icon  string `json:"icon"`

	// Cells are what it writes, by the field of each column it writes.
	Cells map[string]SheetCell `json:"cells"`

	// Findings are those whose first site is in its statement.
	Findings []FileFinding `json:"findings"`
}

// A SheetCell is one statement of a row's block: a field's, or a line of a field's block.
type SheetCell struct {
	Key string `json:"key"`

	// Value is the plain value as written, and "" where IsBlock.
	Value   string `json:"value"`
	IsBlock bool   `json:"isBlock"`

	// KeyTitle is what a player reads of the definition the key names, and the key in plain words
	// where it names none. ValueTitle is the same of the value, and "" where it names none.
	KeyTitle   string `json:"keyTitle"`
	ValueTitle string `json:"valueTitle"`

	// Category is what the value is, and 0 where nothing tells.
	Category document.Category `json:"category"`

	// First is the first statement of a field's block, which stands for the block in its cell,
	// and LineCount how many statements the block has. OpenSheetBlock gives them all.
	First     *SheetCell `json:"first"`
	LineCount int        `json:"lineCount"`

	// Range is where it is written in its row's file.
	Range jomini.Range `json:"range"`
}

// A SheetQuery asks for the rows of a Sheet that fit, in an order, a page at a time.
type SheetQuery struct {
	SheetOptions

	// Search is what a row's title or key holds, in any letter case.
	Search string `json:"search"`

	// Filters are what a row's value of a field must be, by the field.
	Filters map[string]SheetFilter `json:"filters"`

	// SortField is the field the rows are sorted by, and "" for the order written. A row that does
	// not write it comes last either way.
	SortField    string `json:"sortField"`
	IsDescending bool   `json:"isDescending"`

	// IsFoundOnly is whether only the rows with a finding fit.
	IsFoundOnly bool `json:"isFoundOnly"`

	// First is the position of the first row wanted among those that fit, and Count how many.
	First int `json:"first"`
	Count int `json:"count"`
}

// A SheetFilter is what a field's value must be for a row to fit: one that holds Value, or that
// names a definition whose title does, in any letter case; and with IsSetOnly, one written at all.
type SheetFilter struct {
	Value     string `json:"value"`
	IsSetOnly bool   `json:"isSetOnly"`
}

// SheetRows are a page of the rows of a Sheet that fit a SheetQuery, and Count how many fit in all.
type SheetRows struct {
	Rows  []SheetRow `json:"rows"`
	Count int        `json:"count"`
}

// OpenSheet returns the Sheet of the options, from the files' texts as they are now.
func (s *Service) OpenSheet(options SheetOptions) (Sheet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return Sheet{}, err
	}

	return s.findTable(open, options).sheet, nil
}

// ListSheetRows returns the rows of a Sheet that fit a query, in its order, from its First for its
// Count, each whole, with how many fit in all.
func (s *Service) ListSheetRows(query SheetQuery) (SheetRows, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return SheetRows{}, err
	}

	fitting := s.findTable(open, query.SheetOptions).query(query)
	first := min(max(query.First, 0), len(fitting))
	page := fitting[first:min(first+max(query.Count, 0), len(fitting))]

	return SheetRows{Rows: listRows(open.LoadOrder, page), Count: len(fitting)}, nil
}

// ListSheetDefinitions returns the defining occurrence of every row of a Sheet that fits a query,
// in its order, for an act on them all, as Select all. It reads no First and no Count.
func (s *Service) ListSheetDefinitions(query SheetQuery) ([]document.Occurrence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	var defining []document.Occurrence
	for _, fitting := range s.findTable(open, query.SheetOptions).query(query) {
		defining = append(defining, fitting.defining)
	}

	return defining, nil
}

// OpenSheetBlock returns the statements of the block a cell of a Sheet stands for, by where the
// cell is written. A Sheet holds no block whole, since most are never opened.
func (s *Service) OpenSheetBlock(site document.Site) ([]SheetCell, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	walked := open.LoadOrder.FindDocument(site.Path)
	around := walked.ListRecordsAt(site.Range.StartLine, site.Range.StartColumn)
	if len(around) == 0 {
		return nil, nil
	}

	records := around[len(around)-1].Records
	cells := make([]SheetCell, len(records))
	named := make([]*SheetCell, len(records))
	for position, record := range records {
		cells[position] = makeCell(walked, record)
		named[position] = &cells[position]
	}
	fillTitles(open.LoadOrder, named, records)

	return cells, nil
}

// PasteDefinitions adds copied script at the end of a file of a mod of the user's own, as the
// script of definitions pasted in a Sheet, and returns the edit that undoes it.
func (s *Service) PasteDefinitions(path, script string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.apply(open.LoadOrder.BuildAddition("Paste definitions", path, script))
}

// WriteValues writes values in the cells of a Sheet, each a field of a row: typed, pasted, filled,
// cleared by a value of "", or set on every ticked row. It returns the edit that undoes it, under
// the label the act is called by. It returns an error for a row its file no longer has, and for a
// field the row writes as a block.
func (s *Service) WriteValues(label string, values []loadorder.FieldValue) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.apply(open.LoadOrder.BuildValues(label, values))
}

// DeleteDefinitions deletes a Sheet's rows from their files, each named by its Defining, and
// returns the edit that undoes it.
func (s *Service) DeleteDefinitions(defining []document.Occurrence) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.apply(open.LoadOrder.BuildDeletion(describeRows("Delete", open.LoadOrder, defining), defining))
}

// MoveDefinitions moves a Sheet's rows to the end of another file of a mod of the user's own,
// which it makes where there is none, and returns the edit that undoes it.
func (s *Service) MoveDefinitions(defining []document.Occurrence, newPath string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.apply(open.LoadOrder.BuildMove(describeRows("Move", open.LoadOrder, defining), defining, newPath))
}

// ReadDefinitions returns the script of a Sheet's rows as their files write it, each by its Site,
// with a blank line between two.
func (s *Service) ReadDefinitions(sites []document.Site) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	var written []string
	for _, site := range sites {
		walked := open.LoadOrder.FindDocument(site.Path)
		span := jomini.ToSpan(walked.Text.Text, walked.SplitLines(), site.Range)
		written = append(written, walked.Text.Text[span.Start:span.End])
	}

	return strings.Join(written, "\n\n"), nil
}

// findTable returns the table of a Sheet, read again where the open workspace's load order has
// changed since, and keeps it as the one asked last. The caller holds mu.
func (s *Service) findTable(open *workspace.OpenWorkspace, options SheetOptions) *keptSheet {
	// keptCount is how many Sheets' tables are kept: one for each editor group a user works in.
	const keptCount = 4

	s.sheets = slices.DeleteFunc(s.sheets, func(kept *keptSheet) bool { return kept.workspaceID != open.ID })
	asked := &keptSheet{workspaceID: open.ID, options: options}
	if position := slices.IndexFunc(s.sheets, func(kept *keptSheet) bool { return kept.options == options }); position >= 0 {
		asked = s.sheets[position]
		s.sheets = slices.Delete(s.sheets, position, position+1)
	}

	if asked.loadOrder != open.LoadOrder {
		s.readTable(open, asked)
	}
	s.sheets = slices.Insert(s.sheets, 0, asked)
	s.sheets = s.sheets[:min(len(s.sheets), keptCount)]

	return asked
}

// readTable reads the table of a kept Sheet from the open workspace's load order: again the rows
// of each file whose text has changed since, and for every row its title, its icon and its
// findings.
func (s *Service) readTable(open *workspace.OpenWorkspace, kept *keptSheet) {
	loadOrder, options := open.LoadOrder, kept.options
	kept.loadOrder, kept.valueTitles = loadOrder, nil

	// A file's Sheet is of the database of the first definition the file defines.
	if options.Path != "" {
		root, _ := loadOrder.Mounts.FindRoot(options.Path)
		options.Origin = root.Origin
		for _, occurrence := range loadOrder.FindDocument(options.Path).ListDefining() {
			if occurrence.Holder < 0 {
				options.Database = occurrence.Database

				break
			}
		}
	}

	database, ok := loadOrder.Schema.Databases[options.Database]
	if !ok {
		kept.sheet, kept.files = Sheet{}, nil

		return
	}

	definitions, defining := listSheetDefining(loadOrder, options)
	kept.files = kept.readFiles(defining)
	findings := s.listFindings(open, slices.Sorted(maps.Keys(defining))).Findings
	var sheet Sheet
	for position := range kept.files {
		file := &kept.files[position]
		for _, definitionRow := range file.rows {
			// The table keeps no text of a file, so a title is made unique as its values are.
			definition := definitions[definitionRow.defining.Key]
			definitionRow.title, definitionRow.icon = unique.Make(definition.Title).Value(), definition.Icon
			definitionRow.findings = nil
		}

		for _, finding := range findings {
			if definitionRow, ok := file.findRow(finding.Sites); ok {
				definitionRow.findings = append(definitionRow.findings, finding)
				sheet.FoundCount++
			}
		}
		for _, definitionRow := range file.rows {
			if len(definitionRow.findings) > 0 {
				sheet.FoundRowCount++
			}
		}
		sheet.Database.Count += len(file.rows)
	}

	if options.Path != "" && len(kept.files) > 0 {
		sheet.Headings = listHeadings(loadOrder.FindDocument(options.Path).Tree, kept.files[0].rows)
	}

	mod, isMod := loadOrder.FindMod(options.Origin)
	sheet.Database, sheet.Columns = listDatabase(database, sheet.Database.Count), listColumns(database, kept.files)
	sheet.CanEdit = isMod && !mod.IsExternal
	kept.sheet = sheet
}

// A keptSheet is what a Sheet's rows are found, filtered and sorted by, without their cells: what
// is kept of a Sheet so that a page of it is read without every file of the Sheet walked again.
// The Service's mu guards it.
type keptSheet struct {
	workspaceID string
	options     SheetOptions
	loadOrder   *loadorder.LoadOrder // the one it was read from

	sheet Sheet // with no rows
	files []sheetFile

	// valueDatabases are, by field, the database of the definition each value names. valueTitles
	// are, by field, the title of each, looked up when a filter or a sort first needs them.
	valueDatabases map[string]map[string]string
	valueTitles    map[string]map[string]string
}

// A sheetFile is a file a Sheet's rows are read from, with what tells its text from another.
type sheetFile struct {
	path  string
	stamp fileStamp
	rows  []*keptRow
}

// A fileStamp tells a file's text from another: by its open document, else by the file as the
// disk lists it.
type fileStamp struct {
	document *document.Document
	file     files.File
}

// A keptRow is what a Sheet's table keeps of a row.
type keptRow struct {
	defining    document.Occurrence
	site        document.Site // where its whole statement is written
	title, icon string

	// values are what it writes, by the field, as written: "" for a block.
	values map[string]string

	findings []FileFinding
}

// readFiles returns the files of the occurrences that define the rows, by path, in the order of
// their paths: each whose text has not changed with the rows read before, and the others read
// again, 64 at a time, so that the load order holds few files walked at once.
func (t *keptSheet) readFiles(defining map[string][]document.Occurrence) []sheetFile {
	const batchSize = 64

	before := map[string]sheetFile{}
	for _, file := range t.files {
		before[file.path] = file
	}

	read, positions := make([]sheetFile, 0, len(defining)), map[string]int{}
	var changed []string
	for _, path := range slices.Sorted(maps.Keys(defining)) {
		file := sheetFile{path: path, stamp: stampFile(t.loadOrder, path)}
		if kept, ok := before[path]; ok && kept.stamp == file.stamp {
			file.rows = kept.rows
		} else {
			changed = append(changed, path)
		}
		positions[path] = len(read)
		read = append(read, file)
	}

	for batch := range slices.Chunk(changed, batchSize) {
		var occurrences []document.Occurrence
		for _, path := range batch {
			occurrences = append(occurrences, slices.SortedFunc(slices.Values(defining[path]), compareWritten)...)
		}

		for position, record := range t.loadOrder.ListDefiningRecords(occurrences) {
			if record.Reference != nil {
				file := &read[positions[occurrences[position].Site.Path]]
				file.rows = append(file.rows, t.readRow(occurrences[position], record))
			}
		}
	}

	return read
}

// readRow returns what the table keeps of a row, from the record of its statement. Its fields and
// values are made unique, so that the table holds no file's text.
func (t *keptSheet) readRow(defining document.Occurrence, record document.Record) *keptRow {
	definitionRow := &keptRow{defining: defining, site: record.Site, values: map[string]string{}}
	for _, written := range record.Records {
		field := unique.Make(written.Key).Value()

		// A field written twice shows as its first. What a history file writes under a date is no
		// field: every date would be a column of its own.
		_, isRepeated := definitionRow.values[field]
		if _, isDated := jomini.ParseGameDate(field); field == "" || isRepeated || isDated {
			continue
		}

		value := unique.Make(written.Value).Value()
		definitionRow.values[field] = value
		if reference := written.Reference; reference != nil && reference.Role == document.RoleRefers && reference.Key == value {
			if t.valueDatabases == nil {
				t.valueDatabases = map[string]map[string]string{}
			}
			if t.valueDatabases[field] == nil {
				t.valueDatabases[field] = map[string]string{}
			}
			t.valueDatabases[field][value] = reference.Database
		}
	}

	return definitionRow
}

// query returns the rows that fit a query, in its order.
func (t *keptSheet) query(query SheetQuery) []*keptRow {
	query.Search = strings.ToLower(strings.TrimSpace(query.Search))
	for field, filter := range query.Filters {
		filter.Value = strings.ToLower(filter.Value)
		query.Filters[field] = filter
	}

	var fitting []*keptRow
	for _, file := range t.files {
		for _, definitionRow := range file.rows {
			if t.fits(definitionRow, query) {
				fitting = append(fitting, definitionRow)
			}
		}
	}

	if query.SortField != "" {
		titles := t.listValueTitles(query.SortField)
		slices.SortStableFunc(fitting, func(definitionRow, other *keptRow) int {
			return compareRows(definitionRow, other, query, titles)
		})
	}

	return fitting
}

// fits reports whether a row fits a query whose search and filters are in lower case.
func (t *keptSheet) fits(definitionRow *keptRow, query SheetQuery) bool {
	if query.IsFoundOnly && len(definitionRow.findings) == 0 {
		return false
	}
	if !strings.Contains(strings.ToLower(definitionRow.title+" "+definitionRow.defining.Key), query.Search) {
		return false
	}

	for field, filter := range query.Filters {
		value, isSet := definitionRow.values[field]
		if filter.IsSetOnly && !isSet {
			return false
		}
		if filter.Value != "" && !strings.Contains(strings.ToLower(t.listValueTitles(field)[value]+" "+value), filter.Value) {
			return false
		}
	}

	return true
}

// listValueTitles returns the title of the definition each value of a field names, by the value,
// looked up in one batch the first time it is asked for. A value that names none has none.
func (t *keptSheet) listValueTitles(field string) map[string]string {
	if titles, ok := t.valueTitles[field]; ok {
		return titles
	}

	var values []string
	var references []document.Occurrence
	for value, database := range t.valueDatabases[field] {
		values = append(values, value)
		references = append(references, document.Occurrence{Database: database, Key: value})
	}

	titles := map[string]string{}
	for position, title := range t.loadOrder.ListTitles(references) {
		if title != "" {
			titles[values[position]] = title
		}
	}
	if t.valueTitles == nil {
		t.valueTitles = map[string]map[string]string{}
	}
	t.valueTitles[field] = titles

	return titles
}

// findRow returns the row of the file whose statement the first of a finding's sites starts in,
// and false for none.
func (f *sheetFile) findRow(sites []document.Site) (*keptRow, bool) {
	if len(sites) == 0 || sites[0].Path != f.path {
		return nil, false
	}

	at := sites[0].Range
	for _, definitionRow := range f.rows {
		if definitionRow.site.Range.Contains(at.StartLine, at.StartColumn) {
			return definitionRow, true
		}
	}

	return nil, false
}

// stampFile returns what tells the text of a file from another.
func stampFile(loadOrder *loadorder.LoadOrder, path string) fileStamp {
	stamp := fileStamp{document: loadOrder.Documents[files.FoldPath(path)]}
	if position, ok := loadOrder.Mounts.FindFile(path); ok {
		stamp.file = loadOrder.Mounts.Files[position]
	}

	return stamp
}

// listSheetDefining returns the definitions of a Sheet's database in its origin, by their keys,
// and by file the occurrences that define its rows: those of the origin's copies, or of a file's
// Sheet those of its file alone.
func listSheetDefining(
	loadOrder *loadorder.LoadOrder, options SheetOptions,
) (map[string]loadorder.Definition, map[string][]document.Occurrence) {
	definitions, defining := map[string]loadorder.Definition{}, map[string][]document.Occurrence{}
	for _, definition := range loadOrder.List(options.Database, options.Origin) {
		definitions[definition.Key] = definition
		for _, current := range definition.Copies {
			if options.Path == "" && current.Origin == options.Origin {
				defining[current.Site.Path] = append(defining[current.Site.Path], current.Occurrence)
			}
		}
	}

	if options.Path != "" {
		for _, occurrence := range loadOrder.FindDocument(options.Path).ListDefining() {
			if occurrence.Database == options.Database {
				defining[options.Path] = append(defining[options.Path], occurrence)
			}
		}
	}

	return definitions, defining
}

// listRows returns rows of a table whole: with their cells, read from their files, each file once,
// and the titles of what the cells name, looked up in one batch. A row its file no longer has is
// left out.
func listRows(loadOrder *loadorder.LoadOrder, keptRows []*keptRow) []SheetRow {
	defining := make([]document.Occurrence, len(keptRows))
	for position, definitionRow := range keptRows {
		defining[position] = definitionRow.defining
	}

	var sheetRows []SheetRow
	var rowCells [][]SheetCell
	var named []*SheetCell
	var namedRecords []document.Record
	for position, record := range loadOrder.ListDefiningRecords(defining) {
		if record.Reference == nil {
			continue
		}

		definitionRow, walked := keptRows[position], loadOrder.FindDocument(record.Site.Path)
		cells := make([]SheetCell, 0, len(record.Records))
		for _, written := range record.Records {
			_, isShown := definitionRow.values[written.Key]
			isAdded := slices.ContainsFunc(cells, func(cell SheetCell) bool { return cell.Key == written.Key })
			if !isShown || isAdded {
				continue
			}

			cells = append(cells, makeCell(walked, written))
			cell := &cells[len(cells)-1]
			named, namedRecords = append(named, cell), append(namedRecords, written)
			if len(written.Records) > 0 {
				first := makeCell(walked, written.Records[0])
				cell.First, cell.LineCount = &first, len(written.Records)
				named, namedRecords = append(named, &first), append(namedRecords, written.Records[0])
			}
		}

		rowCells = append(rowCells, cells)
		sheetRows = append(sheetRows, SheetRow{
			Defining: definitionRow.defining, Site: record.Site, Title: definitionRow.title, Icon: definitionRow.icon,
			Findings: definitionRow.findings,
		})
	}
	fillTitles(loadOrder, named, namedRecords)

	for position, cells := range rowCells {
		sheetRows[position].Cells = make(map[string]SheetCell, len(cells))
		for _, cell := range cells {
			sheetRows[position].Cells[cell.Key] = cell
		}
	}

	return sheetRows
}

// makeCell returns the cell of a record of a file, without the title of what it names and what
// its block holds.
func makeCell(walked *document.Document, record document.Record) SheetCell {
	at := record.Site.Range
	cell := SheetCell{
		Key: record.Key, KeyTitle: schema.ToLabel(record.Key), Value: record.Value, IsBlock: record.Value == "",
		Range: at,
	}

	// A plain statement on one line ends in its value.
	if !cell.IsBlock && at.StartLine == at.EndLine {
		cell.Category = walked.FindCategory(at.EndLine, at.EndColumn-1)
	}

	return cell
}

// fillTitles gives each cell the title of what its record names, the records' titles looked up in
// one batch: the value's where the value names a definition, else the key's where the key does.
func fillTitles(loadOrder *loadorder.LoadOrder, cells []*SheetCell, records []document.Record) {
	var titled []*SheetCell
	var references []document.Occurrence
	for position, record := range records {
		if record.Reference != nil && record.Reference.Role == document.RoleRefers {
			titled = append(titled, cells[position])
			references = append(references, *record.Reference)
		}
	}

	for position, title := range loadOrder.ListTitles(references) {
		cell := titled[position]
		if references[position].Key == cell.Value {
			cell.ValueTitle = title
		} else {
			cell.KeyTitle = cmp.Or(title, cell.KeyTitle)
		}
	}
}

// listColumns returns the fields the rows of a database's files write, the most written first.
func listColumns(database *schema.Database, sheetFiles []sheetFile) []SheetColumn {
	byField, blockCounts := map[string]*SheetColumn{}, map[string]int{}
	for _, file := range sheetFiles {
		for _, row := range file.rows {
			for field, value := range row.values {
				column := byField[field]
				if column == nil {
					column = &SheetColumn{Field: field, Label: schema.ToLabel(field)}
					if described := database.Fields[field]; described != nil {
						column.Description, column.Choices = described.Description, described.Choices
					}
					byField[field] = column
				}

				column.Count++
				if value == "" {
					blockCounts[field]++
				}
			}
		}
	}

	columns := make([]SheetColumn, 0, len(byField))
	for field, column := range byField {
		column.IsBlock = blockCounts[field]*2 > column.Count
		columns = append(columns, *column)
	}
	slices.SortFunc(columns, func(column, other SheetColumn) int {
		return cmp.Or(cmp.Compare(other.Count, column.Count), cmp.Compare(column.Field, other.Field))
	})

	return columns
}

// listHeadings returns the headings of a file's tree that stand outside its rows.
func listHeadings(tree *jomini.Tree, definitionRows []*keptRow) []SheetHeading {
	// ruleMarks are what a rule is drawn with.
	const ruleMarks = "#-=*~"

	// A written line is a comment that has its line to itself: its words, and whether it ends
	// in a rule.
	type writtenLine struct {
		words   string
		isRuled bool
	}

	if tree == nil {
		return nil
	}

	lines := map[int]writtenLine{}
	for _, span := range tree.Comments {
		line := jomini.ToRange(tree.Text, tree.Lines, span).StartLine
		isInRow := slices.ContainsFunc(definitionRows, func(definitionRow *keptRow) bool {
			return line >= definitionRow.site.Range.StartLine && line <= definitionRow.site.Range.EndLine
		})
		if !tree.IsAlone(span) || isInRow {
			continue
		}

		text := strings.TrimSpace(tree.TextAt(span))
		ruled := len(text) - len(strings.TrimRight(text, ruleMarks))
		lines[line] = writtenLine{words: strings.Trim(text, ruleMarks+" \t"), isRuled: ruled >= 3}
	}

	var headings []SheetHeading
	for _, line := range slices.Sorted(maps.Keys(lines)) {
		above, isAbove := lines[line-1]
		below, isBelow := lines[line+1]
		isUnderRule := isAbove && above.words == "" && above.isRuled
		isOverRule := isBelow && below.words == "" && below.isRuled
		if written := lines[line]; written.words != "" && (written.isRuled || isUnderRule || isOverRule) {
			headings = append(headings, SheetHeading{Title: written.words, Line: line})
		}
	}

	return headings
}

// compareRows compares two rows by the field a query sorts them by: as numbers where both values
// are numbers, else by the title of the definition each names or the value itself. A row that
// does not write the field comes last either way.
func compareRows(definitionRow, other *keptRow, query SheetQuery, titles map[string]string) int {
	value, isSet := definitionRow.values[query.SortField]
	otherValue, isOtherSet := other.values[query.SortField]
	switch {
	case isSet && !isOtherSet:
		return -1
	case !isSet && isOtherSet:
		return 1
	case !isSet:
		return 0
	}

	order := schema.CompareNames(cmp.Or(titles[value], value), cmp.Or(titles[otherValue], otherValue))
	number, err := strconv.ParseFloat(value, 64)
	otherNumber, otherErr := strconv.ParseFloat(otherValue, 64)
	if err == nil && otherErr == nil {
		order = cmp.Compare(number, otherNumber)
	}
	if query.IsDescending {
		return -order
	}

	return order
}

// compareWritten compares two occurrences of a file by the order they are written in.
func compareWritten(occurrence, other document.Occurrence) int {
	return cmp.Compare(occurrence.Position, other.Position)
}

// describeRows returns what an act on a Sheet's rows is called: the one row's key, or how many
// rows of which database.
func describeRows(act string, loadOrder *loadorder.LoadOrder, defining []document.Occurrence) string {
	if len(defining) == 1 {
		return act + " " + defining[0].Key
	}

	label := "definitions"
	if len(defining) > 0 && loadOrder.Schema.Databases[defining[0].Database] != nil {
		label = loadOrder.Schema.Databases[defining[0].Database].Label
	}

	return fmt.Sprintf("%s %d %s", act, len(defining), label)
}
