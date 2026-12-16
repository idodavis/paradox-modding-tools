package loadorder

import (
	"maps"
	"slices"

	"paradox-modding-tools/internal/document"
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
func (l *LoadOrder) Resolve(record document.Record) document.Record {
	r := &resolvedFiles{
		LoadOrder: l, walkedFiles: map[string]*walkedFile{}, found: map[writtenName]*document.Record{},
	}
	defer r.keepWalked()

	switch {
	case record.Reference != nil && record.Reference.Database == coatDatabase:
		return r.resolveCoat(record, 0)
	case record.Reference == nil || record.Reference.Role != document.RoleDefines:
		return r.resolveWidget(record, record.Key, "", nil)
	case record.Reference.Database == schema.GUITypes:
		return r.resolveWidget(record, record.Value, record.Reference.Key, nil)
	}

	return r.resolveWidget(record, "", record.Reference.Key, nil)
}

// resolvedFiles are the load order with the files that one record is resolved from, by path, as far
// as they are walked. holders are the sites of the widgets around the one it is at, and found what
// each key named so far is, nil where the game uses nothing.
type resolvedFiles struct {
	*LoadOrder
	walkedFiles map[string]*walkedFile
	holders     []document.Site
	found       map[writtenName]*document.Record
}

// A writtenName is a key of a database as a file names it.
type writtenName struct {
	database, key, askedFrom string
}

// findRecord returns the record of the definition that a file's own or else the load order's copy
// of a key is, and false where the game uses none. A window names one type hundreds of times.
func (r *resolvedFiles) findRecord(database, key, askedFrom string) (document.Record, bool) {
	named := writtenName{database: database, key: key, askedFrom: askedFrom}
	record, ok := r.found[named]
	if !ok {
		record = r.findWalkedRecord(named)
		r.found[named] = record
	}

	if record == nil {
		return document.Record{}, false
	}

	return *record, true
}

func (r *resolvedFiles) findWalkedRecord(named writtenName) *document.Record {
	definition, ok := r.findDefinition(named.database, named.key, named.askedFrom)
	if !ok || len(definition.Copies) == 0 || !definition.Copies[0].isTaken {
		return nil
	}

	first := definition.Copies[0]
	walked, ok := r.walkedFiles[first.Site.Path]
	if !ok {
		walked = r.findWalked(first.Site.Path)
		r.walkedFiles[first.Site.Path] = walked
	}

	return walked.definitions[first.Position]
}

// keepWalked keeps the files the record was resolved from as those the load order walked last.
func (r *resolvedFiles) keepWalked() {
	r.walked.mu.Lock()
	defer r.walked.mu.Unlock()

	r.walked.byPath = r.walkedFiles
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
func (r *resolvedFiles) resolveWidget(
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

	written := r.listTypeRecords(typeKey, record.Site.Path, 0)
	for _, own := range record.Records {
		written = append(written, writtenRecord{Record: own, writtenIn: writtenIn})
	}

	// A block may stand before the override that replaces it, so the overrides are found first.
	overrides := map[string]writtenRecord{}
	maps.Copy(overrides, above)
	r.applyTemplates(written, overrides, 0)

	record.Records = nil
	for _, applied := range r.applyTemplates(written, overrides, 0) {
		// A block of values alone, as size = { 10 10 }, has nothing to apply.
		isValues := len(applied.Records) > 0 && applied.Records[0].Key == "" && applied.Records[0].Keyword == ""
		if applied.Value == "" && applied.Key != tooltipKey && !isValues {
			applied.Record = r.resolveWidget(applied.Record, applied.Key, applied.writtenIn, overrides)
		}

		record.Records = append(record.Records, applied.Record)
	}

	return record
}

// listTypeRecords returns what the blocks of a type and of those it is made on hold, the first one
// it is made on first. A type that is made on itself ends at the game's own of its key.
func (r *resolvedFiles) listTypeRecords(typeKey, askedFrom string, depth int) []writtenRecord {
	found, ok := r.findRecord(schema.GUITypes, typeKey, askedFrom)
	if typeKey == "" || !ok || depth >= maxDepth {
		return nil
	}

	var written []writtenRecord
	if types := r.Schema.Databases[schema.GUITypes]; types.FoldKey(found.Value) != types.FoldKey(typeKey) {
		written = r.listTypeRecords(found.Value, found.Site.Path, depth+1)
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
func (r *resolvedFiles) applyTemplates(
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
			overrides[current.Value] = current
		case blockKeyword:
			if override, ok := overrides[current.Value]; ok && override.writtenIn != current.writtenIn {
				current = override
			}

			apply(current.Record, current.writtenIn)
		default:
			applied = append(applied, current)
		}
	}

	return applied
}

// coatDatabase is the key of the database of the coats of arms.
const coatDatabase = "coat_of_arms"

// resolveCoat returns the record of a coat, or of a block of one, with what it takes from its
// parent before its own, and each block it holds in turn. A coat written as another's key is that
// one.
func (r *resolvedFiles) resolveCoat(record document.Record, depth int) document.Record {
	const instanceKey = "instance"

	// A layer here is an emblem. The pattern is a plain value, and a sub is a coat of its own.
	isLayer := func(held document.Record) bool { return held.Key == "colored_emblem" || held.Key == "textured_emblem" }
	if depth > maxDepth {
		return record
	}

	if record.Records == nil && record.Value != "" {
		named, ok := r.findRecord(coatDatabase, record.Value, record.Site.Path)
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

		if parent, ok := r.findRecord(coatDatabase, held.Reference.Key, held.Site.Path); ok {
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
