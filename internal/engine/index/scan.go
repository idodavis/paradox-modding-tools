package index

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

const (
	hashOffset uint32 = 2166136261
	hashPrime  uint32 = 16777619
)

var recordPool = sync.Pool{New: func() any { return new([]lang.Record) }}

type collector struct {
	schema      *lang.Schema
	index       *Index
	occurrences []Occurrence
	holders     []int32
	texts       map[int32][2]int32
	values      map[int32]string
	rowDatabase string
	rows        []uint8
}

// Scan builds the index of an install's mounted files in parallel, indexing localization in the
// base language only.
func Scan(
	schema *lang.Schema, mounts *game.Mounts, progress func(stage string, percent int),
) *Index {
	index := newIndex(schema, nil, mounts)
	index.Stamp = time.Now().UnixNano()

	var positions []int32
	for pos, file := range index.Files {
		if file.Format != game.FormatLocalization ||
			slices.Contains([]string{"", loc.BaseLanguage}, findLanguage(file)) {
			positions = append(positions, int32(pos))
		}
	}

	const scanStage = "Reading the game's files"
	progress(scanStage, 0)
	index.scanFiles(schema, positions, func(percent int) { progress(scanStage, percent) })

	progress("Indexing names", -1)
	index.buildPostings()

	return index
}

func findLanguage(file game.File) string {
	return cmp.Or(loc.FindSuffixLanguage(file.Path), loc.FindFolderLanguage(file.Path))
}

// ScanMods builds a mod overlay index on top of install.
func ScanMods(
	schema *lang.Schema, install *Index, roots []game.Root, progress func(percent int),
) (*Index, error) {
	mounts, err := install.Mount(roots)
	if err != nil {
		return nil, err
	}

	unread := listUnread(mounts)
	kept := listKeptSetups(schema, mounts)
	schema.SetDeclared(mounts, mounts.Files[len(install.Files):], unread, kept, ParseFile)

	index := newIndex(schema, install, mounts)
	index.unread = unread
	index.scanFiles(schema, index.ListOwnFiles(), progress)
	index.setSetups(schema.Setups, kept)
	index.buildPostings()

	return index, nil
}

// ScanFiles rescans changed mod files from disk and unlists deleted ones, returning an error if
// any file belongs to the install. It has schema know what the mods that i answers for declare, and
// rescans the other files that this gives another meaning.
func (i *Index) ScanFiles(schema *lang.Schema, changed []game.File) error {
	installFiles := i.countInstallFiles()
	for _, file := range changed {
		if pos, ok := i.FindFile(file.Path); ok && pos < installFiles {
			return fmt.Errorf("%s is a file of the install", file.Path)
		}
	}

	var positions, dropped []int32
	relisted := false
	for _, file := range changed {
		pos, known := i.FindFile(file.Path)
		_, err := os.Stat(file.Path)
		deleted := errors.Is(err, fs.ErrNotExist)
		if !known && deleted {
			continue
		}

		if !known {
			pos = i.Add(file)
			if int(pos) == len(i.Occurrences) {
				i.Occurrences = append(i.Occurrences, nil)
				i.Texts = append(i.Texts, nil)
			}
		}

		relisted = relisted || !known || deleted
		if deleted {
			i.Unlist(file.FoldedPath)
			dropped = append(dropped, pos)
		} else {
			positions = append(positions, pos)
		}
	}

	if relisted {
		i.unread = listUnread(i.Mounts)
	}

	kept := listKeptSetups(schema, i.Mounts)
	redeclared := schema.SetDeclared(i.Mounts, changed, i.unread, kept, ParseFile)
	positions = slices.Concat(
		positions, i.listReread(schema.Setups, kept), i.listCalling(schema, redeclared),
	)
	slices.Sort(positions)
	positions = slices.Compact(positions)

	// The postings find the calls by the occurrences, so these change after it.
	for _, pos := range slices.Concat(positions, dropped) {
		i.Occurrences[pos], i.Texts[pos] = nil, nil
	}

	i.scanFiles(schema, positions, func(int) {})
	i.setSetups(schema.Setups, kept)
	if relisted || len(positions) > 0 {
		i.buildPostings()
	}

	return nil
}

// listCalling returns the scanned files that name one of the given declarations, those of the mods
// that i does not answer for too, so that their calls are right once it does.
func (i *Index) listCalling(schema *lang.Schema, declarations []lang.Reference) []int32 {
	origins := make([]string, len(i.Roots))
	for pos, root := range i.Roots {
		origins[pos] = root.Origin
	}

	var calling []int32
	all, installFiles := i.Narrow(origins), i.countInstallFiles()
	for _, declaration := range declarations {
		for _, site := range all.ListReferencesTo(schema, declaration.Database, declaration.Name) {
			if site.File >= installFiles && i.IsListed(site.File) {
				calling = append(calling, site.File)
			}
		}
	}

	return calling
}

func listUnread(mounts *game.Mounts) map[string]bool {
	unread := make(map[string]bool)
	for pos, file := range mounts.Files {
		if !mounts.IsLoaded(int32(pos)) || mounts.IsUnmounted(int32(pos)) {
			unread[file.FoldedPath] = true
		}
	}

	return unread
}

func listKeptSetups(schema *lang.Schema, mounts *game.Mounts) []string {
	loaded := mounts.ListLoaded(schema.GameRow().BookmarkFolder+"/", game.FormatScript)

	return schema.ListSetups(mounts, loaded, ParseFile)
}

// Clone returns a shallow copy of i safe to mutate with ScanFiles while readers use the original.
func (i *Index) Clone() *Index {
	next := *i
	next.Mounts = i.Mounts.Clone()
	next.Occurrences = slices.Clone(i.Occurrences)
	next.Texts = slices.Clone(i.Texts)
	next.Unmarked = maps.Clone(i.Unmarked)
	for _, table := range next.listTables() {
		table.Texts = slices.Clone(table.Texts)
		table.ordinals = maps.Clone(table.ordinals)
	}

	return &next
}

// Save caches an install Index at filePath, with its occurrences and texts in parts beside it.
func (i *Index) Save(filePath string) error {
	err := eachPart(filePath, len(i.Files), func(partPath string, start, end int) error {
		return files.WriteGob(partPath, &Index{
			Stamp:       i.Stamp,
			Occurrences: i.Occurrences[start:end],
			Texts:       i.Texts[start:end],
		})
	})
	if err != nil {
		return err
	}

	// The file at filePath is the sign of a whole cache, so it is written last.
	rest := *i
	rest.Occurrences, rest.Texts = nil, nil

	return files.WriteGob(filePath, &rest)
}

// eachPart calls visit concurrently for each part of a cache, with the range of files it holds.
func eachPart(filePath string, count int, visit func(partPath string, start, end int) error) error {
	const parts = 32

	var group errgroup.Group
	group.SetLimit(files.Workers)
	for part := range parts {
		group.Go(func() error {
			return visit(fmt.Sprintf("%s.%d", filePath, part), count*part/parts, count*(part+1)/parts)
		})
	}

	return group.Wait()
}

// LoadIndex loads a cached install Index from path and rebuilds its lookup tables and postings.
func LoadIndex(filePath string) (*Index, bool) {
	index, ok := files.ReadGob[*Index](filePath)
	if !ok || index.Mounts == nil {
		return nil, false
	}

	index.Occurrences = make([][]Occurrence, len(index.Files))
	index.Texts = make([][]string, len(index.Files))
	err := eachPart(filePath, len(index.Files), func(partPath string, start, end int) error {
		part, ok := files.ReadGob[*Index](partPath)
		if !ok || part.Stamp != index.Stamp ||
			len(part.Occurrences) != end-start || len(part.Texts) != end-start {
			return fmt.Errorf("%s is no part of the cache", partPath)
		}

		copy(index.Occurrences[start:], part.Occurrences)
		copy(index.Texts[start:], part.Texts)

		return nil
	})
	if err != nil {
		return nil, false
	}

	index.Mounts = game.NewMounts(index.Roots, index.Files)
	index.buildTables()
	index.buildPostings()

	return index, true
}

// ParseFile reads filePath from disk and parses it into a jomini.Tree.
func ParseFile(filePath string) (*jomini.Tree, error) {
	text, err := files.ReadText(filePath)
	if err != nil {
		return nil, err
	}

	return jomini.Parse(text.Text), nil
}

func newIndex(schema *lang.Schema, install *Index, mounts *game.Mounts) *Index {
	index := &Index{
		Mounts:      mounts,
		Game:        schema.Game,
		install:     install,
		Occurrences: make([][]Occurrence, len(mounts.Files)),
		Texts:       make([][]string, len(mounts.Files)),
		Unmarked:    make(map[int32]bool),
	}

	for name, db := range schema.Databases {
		if db.IsCaseless() {
			index.Caseless = append(index.Caseless, name)
		}
	}

	slices.Sort(index.Caseless)
	if install == nil {
		index.buildTables()

		return index
	}

	copy(index.Occurrences, install.Occurrences)
	copy(index.Texts, install.Texts)
	installTables := install.listTables()
	for pos, table := range index.listTables() {
		table.Texts = slices.Clone(installTables[pos].Texts)
		table.install = installTables[pos].ordinals
	}

	return index
}

func (i *Index) buildTables() {
	for _, table := range i.listTables() {
		table.ordinals = make(map[string]uint32, len(table.Texts))
		for ordinal, text := range table.Texts {
			cloned := strings.Clone(text)
			table.Texts[ordinal] = cloned
			table.ordinals[cloned] = uint32(ordinal)
		}

		table.Intern("")
	}
}

func (i *Index) listTables() []*Table {
	return []*Table{&i.Databases, &i.Names, &i.Modes, &i.Languages}
}

func (i *Index) scanFiles(schema *lang.Schema, positions []int32, progress func(percent int)) {
	total := int64(len(positions))
	if total == 0 {
		return
	}

	var group errgroup.Group
	var lock sync.RWMutex
	var done atomic.Int64
	group.SetLimit(files.Workers)

	for _, pos := range positions {
		group.Go(func() error {
			i.buildFile(&lock, schema, pos)
			if count := done.Add(1); count*100/total > (count-1)*100/total {
				progress(int(count * 100 / total))
			}

			return nil
		})
	}

	_ = group.Wait()
}

func (i *Index) buildFile(lock *sync.RWMutex, schema *lang.Schema, pos int32) {
	tables := &Index{Mounts: i.Mounts, Game: i.Game, Caseless: i.Caseless}
	tables.buildTables()
	var occurrences []Occurrence
	var texts []string

	switch format := i.Files[pos].Format; {
	case format == game.FormatLocalization:
		source := i.readSource(pos)
		occurrences, texts = tables.buildEntries(schema, pos, source.Text)
		lock.Lock()
		if source.Encoding == files.EncodingUTF8BOM {
			delete(i.Unmarked, pos)
		} else {
			i.Unmarked[pos] = true
		}
		lock.Unlock()

	case format == game.FormatTable:
		occurrences = tables.buildRows(schema, pos, i.readSource(pos).Text)

	case format.IsScript():
		col := &collector{schema: schema, index: tables}
		occurrences, texts = col.collect(jomini.Parse(i.readSource(pos).Text), i.Files[pos])

	default:
		return
	}

	// A clone leaves behind the room the slices grew and never used.
	occurrences, texts = slices.Clone(occurrences), slices.Clone(texts)
	i.Occurrences[pos], i.Texts[pos] = occurrences, texts
	i.internFile(lock, tables, occurrences)
}

func (i *Index) readSource(pos int32) files.Text {
	content, err := files.ReadContent(i.Files[pos].Path)
	if err != nil {
		i.Files[pos].Hash = ""

		return files.Text{}
	}

	i.Files[pos].Hash = files.HashContent(content)

	return files.DecodeText(content)
}

func (i *Index) buildEntries(
	schema *lang.Schema, pos int32, source string,
) ([]Occurrence, []string) {
	file := loc.Parse(source, i.Files[pos].Path)
	language := uint8(i.Languages.Intern(file.Language))
	var occurrences []Occurrence
	var texts []string

	for entryIdx, rec := range schema.WalkEntries(file) {
		entry, parent := file.Entries[entryIdx], int32(len(occurrences))
		occ := i.makeOccurrence(RoleLocalizes, lang.LocalizationDatabase, entry.Key, entry.KeySpan)
		occ.Language = language
		occ.Line = int32(file.Lines.ToPosition(entry.Span.Start).Line)
		occurrences = append(occurrences, occ)
		texts = append(texts, strings.Clone(entry.Text))

		for _, ref := range rec.References {
			refOcc := i.makeOccurrence(RoleRefers, ref.Database, ref.Name, ref.Span)
			refOcc.Line = int32(file.Lines.ToPosition(ref.Span.Start).Line)
			refOcc.Parent, refOcc.Language = parent, language
			occurrences = append(occurrences, refOcc)
			texts = append(texts, "")
		}
	}

	return occurrences, texts
}

func (i *Index) buildRows(schema *lang.Schema, pos int32, source string) []Occurrence {
	db, ok := schema.FindDatabase(i.Files[pos])
	if !ok || db.Facts.Key.Kind != facts.KeyFirstColumn {
		return nil
	}

	var occurrences []Occurrence
	for _, row := range game.ListRows(source) {
		span := jomini.Span{Start: row.Start, End: row.Start + len(row.Name)}
		occ := i.makeOccurrence(RoleDefines, db.Name, row.Name, span)
		occ.Line, occ.Own = int32(row.Line), true
		occurrences = append(occurrences, occ)
	}

	return occurrences
}

func (c *collector) collect(tree *jomini.Tree, file game.File) ([]Occurrence, []string) {
	list := recordPool.Get().(*[]lang.Record)
	records, _ := c.schema.Walk(tree, file, *list)
	defer func() {
		*list = lang.ClearRecords(records)
		recordPool.Put(list)
	}()

	c.holders = make([]int32, len(records))
	c.texts = make(map[int32][2]int32)
	c.values = make(map[int32]string)

	for pos := range records {
		c.collectStatement(tree, int32(pos), &records[pos])
	}

	if len(c.values) == 0 {
		return c.occurrences, nil
	}

	values := make([]string, len(c.occurrences))
	for pos, val := range c.values {
		values[pos] = val
	}

	return c.occurrences, values
}

func (c *collector) collectStatement(tree *jomini.Tree, stmt int32, rec *lang.Record) {
	holder := int32(-1)
	if stmt > 0 {
		holder = c.holders[tree.Statements[stmt].Parent]
	}

	if def := rec.Definition; rec.Defines {
		occ := c.index.makeOccurrence(RoleDefines, def.Database, def.Name, def.Span)
		occ.Mode = uint8(c.index.Modes.Intern(def.Mode))
		occ.Priority = int16(def.Priority)
		occ.Local, occ.Own = def.Local, def.IsOwn()
		occ.Line = int32(tree.Lines.ToPosition(def.Span.Start).Line)
		occ.Parent, occ.Statement = holder, def.Statement
		occ.Hash = hashText(tree.Text(tree.Statements[def.Statement].Span))
		holder = int32(len(c.occurrences))
		c.occurrences = append(c.occurrences, occ)
		if def.Database == lang.DefinesDatabase {
			valSpan := tree.Statements[def.Statement].ResolveValueSpan()
			c.values[holder] = strings.Clone(tree.Unquoted(valSpan))
		}

		title, _ := lang.FindTextKey(tree, stmt, lang.TitleKey)
		desc, _ := lang.FindTextKey(tree, stmt, lang.DescriptionKey)
		if title+desc > 0 {
			c.texts[holder] = [2]int32{title, desc}
		}
	}

	c.holders[stmt] = holder
	texts := c.texts[holder]
	for _, ref := range rec.References {
		occ := c.index.makeOccurrence(RoleRefers, ref.Database, ref.Name, ref.Span)
		occ.Line = int32(tree.Lines.ToPosition(ref.Span.Start).Line)
		occ.Parent, occ.Statement = holder, stmt
		occ.Firing = c.countFiring(tree, stmt, rec, ref)
		occ.Relation = c.findRelationRow(rec, ref)
		if holder >= 0 && ref.Database == lang.LocalizationDatabase {
			occ.Titles, occ.Describes = stmt == texts[0], stmt == texts[1]
		}

		if holder >= 0 && (ref.Picture != lang.PictureNone || ref.Database == lang.FilesDatabase) {
			occ.Picture = ref.Picture
			occ.Conditional = isGuarded(tree, stmt, c.occurrences[holder].Statement)
		}

		c.occurrences = append(c.occurrences, occ)
	}

	c.occurrences = append(c.occurrences, c.spellRelations(tree, stmt, holder, rec)...)
}

func isGuarded(tree *jomini.Tree, stmt, defStmt int32) bool {
	for block := tree.Statements[stmt].Parent; block > defStmt; block = tree.Statements[block].Parent {
		if _, ok := tree.FindChild(block, lang.TriggerKey); ok {
			return true
		}
	}

	return false
}

func hashText(text string) uint32 {
	hash := hashOffset
	for pos := range len(text) {
		if ch := text[pos]; !strings.ContainsRune(" \t\r\n", rune(ch)) {
			hash = (hash ^ uint32(ch)) * hashPrime
		}
	}

	return hash
}

func (i *Index) makeOccurrence(role Role, database, name string, span jomini.Span) Occurrence {
	return Occurrence{
		Span:     span,
		Database: uint16(i.Databases.Intern(database)),
		Name:     i.Names.Intern(i.ToCaseless(database, name)),
		Role:     role,
		Parent:   -1,
	}
}

// ToCaseless lowercases text when database matches keys without regard to case.
func (i *Index) ToCaseless(database, text string) string {
	if slices.Contains(i.Caseless, database) {
		return strings.ToLower(text)
	}

	return text
}

func (i *Index) internFile(lock *sync.RWMutex, tables *Index, occurrences []Occurrence) {
	if len(occurrences) == 0 {
		return
	}

	databases := internAll(lock, &i.Databases, tables.Databases.Texts)
	names := internAll(lock, &i.Names, tables.Names.Texts)
	modes := internAll(lock, &i.Modes, tables.Modes.Texts)
	languages := internAll(lock, &i.Languages, tables.Languages.Texts)

	for pos := range occurrences {
		occ := &occurrences[pos]
		occ.Database = uint16(databases[occ.Database])
		occ.Name = names[occ.Name]
		occ.Mode = uint8(modes[occ.Mode])
		occ.Language = uint8(languages[occ.Language])
	}
}

func internAll(lock *sync.RWMutex, table *Table, texts []string) []uint32 {
	ordinals := make([]uint32, len(texts))
	var missing []int

	lock.RLock()
	for pos, text := range texts {
		if ordinal, ok := table.Lookup(text); ok {
			ordinals[pos] = ordinal
		} else {
			missing = append(missing, pos)
		}
	}
	lock.RUnlock()

	if len(missing) == 0 {
		return ordinals
	}

	lock.Lock()
	defer lock.Unlock()

	for _, pos := range missing {
		ordinals[pos] = table.Intern(texts[pos])
	}

	return ordinals
}
