package loadorder

import (
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// maxDepth is how deep types, templates and parents may be made from others.
const maxDepth = 8

// Resolve returns a record of a GUI file, or a coat of arms, with all it is made from applied. Its
// block then holds what the game reads for it, in the order the game applies it, so that the last
// record of a key is the one that holds and those before it are the ones it replaced. Each record
// still has the site it is written at. What names a type, a template or a coat that nothing
// defines stays as it is, and so does the tooltip of a widget, which is a window of its own.
//
// A widget takes the records of its type's base first, then of its type, then its own. A template's
// stand where it is used, and the block of a blockoverride where the block of its name is. A coat
// takes its parent's before its own, but for the parent's instances, and for its emblems where the
// coat writes its own.
//
// Each value has the number or the color the game reads for it, and one drawn from a list, as
// color1 = list "x", holds the list's records as its own.
func (l *LoadOrder) Resolve(record document.Record) document.Record {
	r := newResolver(l)
	if record.Reference != nil && record.Reference.Database == CoatDatabase {
		return r.readValue(r.resolveCoat(record, 0), nil)
	}

	typeKey, writtenIn := findType(record)

	return r.readValue(r.resolveWidget(record, typeKey, writtenIn, nil), nil)
}

// ListApplied returns what a record of a GUI file holds once its type and its templates are
// applied, in the order the game applies it. Each record is as it is written: Resolve works out
// the block of each in turn too, and the values, which for a window is all it holds.
func (l *LoadOrder) ListApplied(record document.Record) []document.Record {
	typeKey, writtenIn := findType(record)
	applied, _ := newResolver(l).applyWidget(record, typeKey, writtenIn, nil)
	records := make([]document.Record, len(applied))
	for position, written := range applied {
		records[position] = written.Record
	}

	return records
}

// findType returns the key of the type a record of a GUI file is made on, and the key of the type
// or the template it defines, each "" where it has none. A widget is made on the type its key
// names.
func findType(record document.Record) (typeKey, writtenIn string) {
	switch reference := record.Reference; {
	case reference == nil || reference.Role != document.RoleDefines:
		return record.Key, ""
	case reference.Database == schema.GUITypes:
		return record.Tag, reference.Key
	default:
		return "", reference.Key
	}
}

// A resolver works out one answer of Resolve. holders are the sites of the widgets around the one
// it is at, and found what each key named so far is, nil where the game uses nothing.
type resolver struct {
	*LoadOrder
	holders []document.Site
	found   map[writtenName]*document.Record
}

func newResolver(l *LoadOrder) *resolver {
	return &resolver{LoadOrder: l, found: map[writtenName]*document.Record{}}
}

// A writtenName is a key of a database as a file names it.
type writtenName struct {
	database, key, askedFrom string
}

// findRecord returns the record of the definition that a file's own or else the load order's copy
// of a key is, and false where the game uses none. A window names one type hundreds of times.
func (r *resolver) findRecord(database, key, askedFrom string) (document.Record, bool) {
	named := writtenName{database: database, key: key, askedFrom: askedFrom}
	record, ok := r.found[named]
	if !ok {
		if found, isFound := r.FindRecord(database, key, askedFrom); isFound {
			record = &found
		}
		r.found[named] = record
	}

	if record == nil {
		return document.Record{}, false
	}

	return *record, true
}

// A writtenRecord is a record with the key of the type or the template whose block it is written
// in, "" for a widget's own.
type writtenRecord struct {
	document.Record
	writtenIn string
}

// resolveWidget returns a widget's record with all it is made from applied, and each block it holds
// in turn. typeKey is the key of the widget's type, writtenIn that of the type or the template it
// is written in, and above holds the overrides of the widgets around it, by the name of the block
// each replaces. A widget that comes to hold itself, as by an override written inside what it
// replaces, stays as it is there.
func (r *resolver) resolveWidget(
	record document.Record, typeKey, writtenIn string, above map[string]writtenRecord,
) document.Record {
	const tooltipKey = "tooltipwidget"

	// A list may stand in a list, whose type is written at one site, so the second time is no loop.
	position := slices.Index(r.holders, record.Site)
	if position >= 0 && slices.Contains(r.holders[position+1:], record.Site) {
		return record
	}

	r.holders = append(r.holders, record.Site)
	defer func() { r.holders = r.holders[:len(r.holders)-1] }()

	written, overrides := r.applyWidget(record, typeKey, writtenIn, above)
	record.Records = nil
	for _, applied := range written {
		// A block of values alone, as size = { 10 10 }, has nothing to apply.
		isValues := len(applied.Records) > 0 && applied.Records[0].Key == "" && applied.Records[0].Keyword == ""
		isPlain := applied.Value != "" || applied.Tag != ""
		if !isPlain && applied.Key != tooltipKey && !isValues {
			applied.Record = r.resolveWidget(applied.Record, applied.Key, applied.writtenIn, overrides)
		}

		record.Records = append(record.Records, applied.Record)
	}

	return record
}

// applyWidget returns what a widget holds, its type's records before its own and each template's
// in place of what uses it, with the overrides that hold inside it: those of the widgets around
// it, and its own over them.
func (r *resolver) applyWidget(
	record document.Record, typeKey, writtenIn string, above map[string]writtenRecord,
) ([]writtenRecord, map[string]writtenRecord) {
	written := r.listTypeRecords(typeKey, record.Site.Path, 0)
	for _, own := range record.Records {
		written = append(written, writtenRecord{Record: own, writtenIn: writtenIn})
	}

	// A block may stand before the override that replaces it, so the overrides are found first.
	overrides := map[string]writtenRecord{}
	maps.Copy(overrides, above)
	r.applyTemplates(written, overrides, 0)

	return r.applyTemplates(written, overrides, 0), overrides
}

// listTypeRecords returns what the blocks of a type and of those it is made on hold, the first one
// it is made on first. A type that is made on itself ends at the game's own of its key.
func (r *resolver) listTypeRecords(typeKey, askedFrom string, depth int) []writtenRecord {
	found, ok := r.findRecord(schema.GUITypes, typeKey, askedFrom)
	if typeKey == "" || !ok || depth >= maxDepth {
		return nil
	}

	var written []writtenRecord
	if types := r.Schema.Databases[schema.GUITypes]; types.FoldKey(found.Tag) != types.FoldKey(typeKey) {
		written = r.listTypeRecords(found.Tag, found.Site.Path, depth+1)
	}

	for _, record := range found.Records {
		written = append(written, writtenRecord{Record: record, writtenIn: typeKey})
	}

	return written
}

// applyTemplates returns the given records with each template's in place of what uses it, and with
// each named block's own records, or those of the override of its name, in place of the block. An
// override is added to the given ones, over the one before it, and is in no answer. A block that
// the same type or template writes as its override keeps its own records.
func (r *resolver) applyTemplates(
	written []writtenRecord, overrides map[string]writtenRecord, depth int,
) []writtenRecord {
	const (
		blockKeyword    = "block"
		overrideKeyword = "blockoverride"
	)

	if depth > maxDepth {
		return nil
	}

	var applied []writtenRecord
	apply := func(record document.Record, writtenIn string) {
		var inside []writtenRecord
		for _, held := range record.Records {
			inside = append(inside, writtenRecord{Record: held, writtenIn: writtenIn})
		}

		applied = append(applied, r.applyTemplates(inside, overrides, depth+1)...)
	}

	for _, current := range written {
		reference := current.Reference
		if reference != nil && reference.Database == schema.GUITemplates && reference.Role == document.RoleRefers {
			if template, ok := r.findRecord(schema.GUITemplates, reference.Key, reference.Site.Path); ok {
				apply(template, reference.Key)

				continue
			}
		}

		switch current.Keyword {
		case overrideKeyword:
			overrides[current.Tag] = current
		case blockKeyword:
			if override, ok := overrides[current.Tag]; ok && override.writtenIn != current.writtenIn {
				current = override
			}

			apply(current.Record, current.writtenIn)
		default:
			applied = append(applied, current)
		}
	}

	return applied
}

// CoatDatabase is the key of the database of the coats of arms.
const CoatDatabase = "coat_of_arms"

// resolveCoat returns the record of a coat, or of a block of one, with what it takes from its
// parent before its own, and each block it holds in turn. A coat written as another's key is that
// one.
func (r *resolver) resolveCoat(record document.Record, depth int) document.Record {
	const instanceKey = "instance"

	// A layer here is an emblem. The pattern is a plain value, and a sub is a coat of its own.
	isLayer := func(held document.Record) bool { return held.Key == "colored_emblem" || held.Key == "textured_emblem" }
	if depth > maxDepth {
		return record
	}

	if record.Records == nil && record.Value != "" {
		named, ok := r.findRecord(CoatDatabase, record.Value, record.Site.Path)
		if ok {
			record.Records = r.resolveCoat(named, depth+1).Records
		}

		return record
	}

	var parents, own []document.Record
	for _, held := range record.Records {
		if len(held.Records) > 0 {
			held = r.resolveCoat(held, depth+1)
		}

		own = append(own, held)
		if held.Field == nil || held.Field.Relation != schema.RelationParent || held.Reference == nil {
			continue
		}

		if parent, ok := r.findRecord(CoatDatabase, held.Reference.Key, held.Site.Path); ok {
			parents = r.resolveCoat(parent, depth+1).Records
		}
	}

	hasLayer := slices.ContainsFunc(own, isLayer)
	parents = slices.DeleteFunc(parents, func(held document.Record) bool {
		return held.Key == instanceKey || hasLayer && isLayer(held)
	})
	record.Records = slices.Concat(parents, own)

	return record
}

// readValue returns a record with what the game reads for its value and for each in its block. It
// changes none of the records given, which a walked file holds. lists are the keys of the lists it
// is in, of which none is read again inside itself.
func (r *resolver) readValue(record document.Record, lists []string) document.Record {
	const listTag = "list"

	reference := record.Reference
	isRead := record.Value != ""
	switch {
	case isRead && record.Tag == listTag:
		if !slices.Contains(lists, record.Value) {
			record.Records = r.findListRecords(record)
		}
		lists = append(slices.Clone(lists), record.Value)
	case isRead && reference != nil && reference.Database == namedColors && reference.Role == document.RoleRefers:
		if named, ok := r.findRecord(namedColors, reference.Key, reference.Site.Path); ok {
			record.Color = toColor(named)
		}
	case isRead:
		record.Number = r.resolveNumber(record)
	case record.Tag != "":
		record.Color = toColor(record)
	}

	held := record.Records
	record.Records = nil
	for _, inside := range held {
		record.Records = append(record.Records, r.readValue(inside, lists))
	}

	return record
}

// namedColors is the key of the database of the named colors.
const namedColors = "named_colors"

// A NamedColor is a color that script can write by its key.
type NamedColor struct {
	Key   string       `json:"key"`
	Color jomini.Color `json:"color"`
}

// ListNamedColors returns the named colors, in the order of their keys.
func (l *LoadOrder) ListNamedColors() []NamedColor {
	var colors []NamedColor
	for _, key := range l.ListKeys(namedColors, "") {
		// A list of colors is named where a color is, and is none.
		named, _ := l.FindRecord(namedColors, key, "")
		if color := toColor(named); color != nil {
			colors = append(colors, NamedColor{Key: key, Color: *color})
		}
	}

	return colors
}

// findListRecords returns the records of the list a value is drawn from, each option written after
// its weight, and nil for a list that nothing defines.
func (r *resolver) findListRecords(record document.Record) []document.Record {
	for _, database := range []string{"color_lists", "template_lists"} {
		if list, ok := r.findRecord(database, record.Value, record.Site.Path); ok {
			return list.Records
		}
	}

	return nil
}

// toColor returns the color a record's block writes, and nil where it writes none.
func toColor(record document.Record) *jomini.Color {
	block := jomini.ColorBlock{Tag: jomini.ColorTag(record.Tag)}
	for _, channel := range record.Records {
		block.Parts = append(block.Parts, channel.Value)
	}

	color, ok := block.ToColor()
	if !ok {
		return nil
	}

	return &color
}

// resolveNumber returns the number a record's plain value stands for, and nil where that is none. A
// constant and an expression are worked out from the constants of the record's own file.
func (r *resolver) resolveNumber(record document.Record) *float64 {
	if number, ok := jomini.ParseNumber(record.Value); ok {
		return &number
	}
	if !strings.HasPrefix(record.Value, "@") {
		return nil
	}

	// The file may be gone since the record was read.
	tree := r.FindDocument(record.Site.Path).Tree
	if tree == nil {
		return nil
	}

	statement, ok := tree.LookupStatementAt(record.Site.Range)
	if !ok {
		return nil
	}

	number, ok := tree.ResolveNumber(tree.Statements[statement].Value)
	if !ok {
		return nil
	}

	return &number
}
