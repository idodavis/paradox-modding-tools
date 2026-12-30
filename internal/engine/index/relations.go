package index

import (
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
)

// RelationKind names what ties two definitions together other than a firing.
type RelationKind string

// RelationKind constants mapped from databases.yaml relation verbs.
const (
	RelationLevel      RelationKind = "level"
	RelationPart       RelationKind = "part"
	RelationConsumes   RelationKind = "consumes"
	RelationProduces   RelationKind = "produces"
	RelationBoost      RelationKind = "boost"
	RelationGives      RelationKind = "gives"
	RelationEmployment RelationKind = "employment"
	RelationUnlock     RelationKind = "unlock"
	RelationRequires   RelationKind = "requires"
	RelationEra        RelationKind = "era"
	RelationResource   RelationKind = "resource"
	RelationAccess     RelationKind = "access"
)

const (
	relationSameKey       = "same key"
	relationWrittenInside = "written inside"
)

var verbKinds = map[string]struct {
	kind     RelationKind
	backward bool
}{
	"part of":         {RelationPart, false},
	"has part":        {RelationPart, true},
	"next level":      {RelationLevel, false},
	"previous level":  {RelationLevel, true},
	"requires":        {RelationRequires, false},
	"unlocks":         {RelationUnlock, false},
	"unlocked by":     {RelationUnlock, true},
	"produces":        {RelationProduces, false},
	"consumes":        {RelationConsumes, false},
	"boosts":          {RelationBoost, false},
	"gives":           {RelationGives, false},
	"employs":         {RelationEmployment, false},
	"needs access to": {RelationAccess, false},
	"has resource":    {RelationResource, true},
	"era":             {RelationEra, false},
}

// Relation is one directed non-firing tie between two definitions.
type Relation struct {
	Source    Site         `json:"source"`
	Target    Site         `json:"target"`
	Kind      RelationKind `json:"relation"`
	Reference Site         `json:"reference"`
	AmountKey string       `json:"amountKey,omitempty"`
	Share     bool         `json:"share,omitempty"`
	Count     int          `json:"count,omitempty"`
}

// ListRelations returns every relation with definition at either end, filtered to kinds when any
// are given.
func (i *Index) ListRelations(
	schema *lang.Schema, definition Site, kinds ...RelationKind,
) []Relation {
	copies := i.ListActing(schema, i.ToReference(definition), definition.File)
	var relations []Relation

	for _, written := range copies {
		for _, refSite := range i.listHeld(written, RoleRefers) {
			row, ok := i.findRelationRow(schema, refSite)
			if !ok || !matchesRelationKind(row.Item, kinds) {
				continue
			}

			for _, target := range i.resolveRelated(row, refSite) {
				if winner, kept := i.FindKeptLocal(schema, target, refSite.File); kept {
					relations = append(relations, makeRelation(row, definition, winner.Site, refSite))
				}
			}
		}
	}

	naming := i.listNamingRelations(schema, definition, kinds)
	placed := i.listPlacedRelations(schema, definition, copies, kinds)

	return slices.Concat(relations, naming, placed)
}

func (i *Index) listPlacedRelations(
	schema *lang.Schema, definition Site, copies []Site, kinds []RelationKind,
) []Relation {
	ref := i.ToReference(definition)
	parent, isNested := i.FindDefinition(definition)
	var relations []Relation

	for _, dbName := range schema.RelationDatabases {
		for _, row := range schema.Databases[dbName].Facts.Relations {
			if !matchesRelationKind(row.Item, kinds) {
				continue
			}

			isWriter := dbName == ref.Database
			isTarget := slices.Contains(row.Item.Targets, ref.Database)
			switch {
			case row.Name == relationSameKey && isWriter:
				for _, target := range row.Item.Targets {
					if winner, ok := i.FindKept(schema, lang.Reference{Database: target, Name: ref.Name}); ok {
						relations = append(relations, makeRelation(row, definition, winner.Site, definition))
					}
				}

			case row.Name == relationSameKey && isTarget:
				if winner, ok := i.FindKept(schema, lang.Reference{Database: dbName, Name: ref.Name}); ok {
					relations = append(relations, makeRelation(row, winner.Site, definition, winner.Site))
				}

			case row.Name == relationWrittenInside && isWriter && isNested &&
				slices.Contains(row.Item.Targets, i.ToReference(parent).Database):
				if winner, ok := i.FindKeptLocal(schema, i.ToReference(parent), parent.File); ok {
					relations = append(relations, makeRelation(row, definition, winner.Site, definition))
				}

			case row.Name == relationWrittenInside && isTarget:
				for _, written := range copies {
					for _, held := range i.listHeld(written, RoleDefines) {
						if i.ToReference(held).Database == dbName {
							relations = append(relations, makeRelation(row, held, definition, held))
						}
					}
				}
			}
		}
	}

	return relations
}

func (i *Index) listNamingRelations(
	schema *lang.Schema, definition Site, kinds []RelationKind,
) []Relation {
	ref := i.ToReference(definition)
	refs := i.ListReferencesTo(schema, ref.Database, ref.Name)
	for _, dbName := range schema.RelationDatabases {
		for _, row := range schema.Databases[dbName].Facts.Relations {
			_, pat := splitRelationField(row)
			if pat != "" && slices.Contains(row.Item.Targets, ref.Database) && schema.ModifierTypes != "" {
				key := strings.Replace(pat, "*", ref.Name, 1)
				refs = slices.Concat(refs, i.ListReferencesTo(schema, schema.ModifierTypes, key))
			}
		}
	}

	var relations []Relation
	counted := make(map[string]int)
	writers := make(map[Site]bool)

	for _, refSite := range refs {
		row, ok := i.findRelationRow(schema, refSite)
		if !ok || !matchesRelationKind(row.Item, kinds) {
			continue
		}

		if !slices.ContainsFunc(i.resolveRelated(row, refSite), func(r lang.Reference) bool {
			return r.ToID() == ref.ToID()
		}) {
			continue
		}

		parent, _ := i.FindDefinition(refSite)
		holder := i.ToReference(parent)
		winner, kept := i.FindKeptLocal(schema, holder, parent.File)
		isCountedRow := row.Item.Amount == "count"
		if !kept || !i.isActing(winner, parent) || (isCountedRow && writers[winner.Site]) {
			continue
		}

		rel := makeRelation(row, winner.Site, definition, refSite)
		pos, isCounted := counted[holder.Database]
		switch {
		case isCountedRow && isCounted:
			relations[pos].Count++
		case isCountedRow:
			rel.Count, counted[holder.Database] = 1, len(relations)
			relations = append(relations, rel)
		default:
			relations = append(relations, rel)
		}

		writers[winner.Site] = true
	}

	return relations
}

// IsSpelled reports whether refSite is a target key spelled inside a compound modifier key such as
// trade_good_wood_production_add.
func (i *Index) IsSpelled(schema *lang.Schema, refSite Site) bool {
	row, ok := i.findRelationRow(schema, refSite)
	if !ok {
		return false
	}

	_, pat := splitRelationField(row)

	return pat != "" && slices.Contains(row.Item.Targets, i.ToReference(refSite).Database)
}

// findRelationRow returns the row of the database that writes refSite which refSite's Relation
// numbers from 1.
func (i *Index) findRelationRow(
	schema *lang.Schema, refSite Site,
) (facts.Named[facts.Relation], bool) {
	number := int(i.Occurrence(refSite).Relation)
	parent, ok := i.FindDefinition(refSite)
	if number == 0 || !ok || schema == nil {
		return facts.Named[facts.Relation]{}, false
	}

	db := schema.Databases[i.ToReference(parent).Database]
	if db == nil || number > len(db.Facts.Relations) {
		return facts.Named[facts.Relation]{}, false
	}

	return db.Facts.Relations[number-1], true
}

func (i *Index) resolveRelated(row facts.Named[facts.Relation], refSite Site) []lang.Reference {
	ref := i.ToReference(refSite)
	_, pat := splitRelationField(row)
	if name, ok := cutRelationKey(pat, ref.Name); ok && !slices.Contains(row.Item.Targets, ref.Database) {
		refs := make([]lang.Reference, 0, len(row.Item.Targets))
		for _, target := range row.Item.Targets {
			refs = append(refs, lang.Reference{Database: target, Name: name})
		}

		return refs
	}

	return []lang.Reference{ref}
}

func (i *Index) listHeld(definition Site, role Role) []Site {
	var sites []Site
	occurrences := i.Occurrences[definition.File]
	for pos := definition.Occurrence + 1; int(pos) < len(occurrences); pos++ {
		occ := occurrences[pos]
		if occ.Parent < definition.Occurrence {
			break
		}

		if occ.Role == role && occ.Parent == definition.Occurrence {
			sites = append(sites, Site{File: definition.File, Occurrence: pos})
		}
	}

	return sites
}

func matchesRelationKind(rel facts.Relation, kinds []RelationKind) bool {
	info := verbKinds[rel.Verb]

	return len(kinds) == 0 || slices.Contains(kinds, info.kind)
}

func makeRelation(row facts.Named[facts.Relation], writer, named, refSite Site) Relation {
	info := verbKinds[row.Item.Verb]
	amountKey := row.Item.Amount
	if amountKey == "count" {
		amountKey = ""
	}

	rel := Relation{
		Source:    writer,
		Target:    named,
		Kind:      info.kind,
		Reference: refSite,
		AmountKey: amountKey,
		Share:     strings.HasSuffix(row.Name, "_mult"),
	}
	if info.backward {
		rel.Source, rel.Target = named, writer
	}

	return rel
}

func splitRelationField(row facts.Named[facts.Relation]) (keyPath, pattern string) {
	base := path.Base(row.Name)
	if len(row.Item.Targets) > 0 && base != "*" && base != "**" && strings.Contains(base, "*") {
		dir := path.Dir(row.Name)
		if dir == "." {
			dir = ""
		}

		return dir, base
	}

	return row.Name, ""
}

func cutRelationKey(tmpl, key string) (string, bool) {
	prefix, suffix, ok := strings.Cut(tmpl, "*")
	fits := ok && len(key) > len(prefix)+len(suffix) &&
		strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix)
	if !fits {
		return "", false
	}

	return key[len(prefix) : len(key)-len(suffix)], true
}

func (c *collector) listRelationRows(database string) []uint8 {
	if database == c.rowDatabase {
		return c.rows
	}

	c.rowDatabase, c.rows = database, nil
	db := c.schema.Databases[database]
	if db == nil {
		return nil
	}

	for pos, row := range db.Facts.Relations {
		if pos < 254 && row.Name != relationWrittenInside && row.Name != relationSameKey {
			c.rows = append(c.rows, uint8(pos))
		}
	}

	return c.rows
}

func (c *collector) findRelationRow(rec *lang.Record, reference lang.Reference) uint8 {
	rows := c.listRelationRows(rec.Database)
	if len(rows) == 0 {
		return 0
	}

	db := c.schema.Databases[rec.Database]
	keys := listRecordKeyPath(rec)
	for _, pos := range rows {
		row := db.Facts.Relations[pos]
		keyPath, pat := splitRelationField(row)
		_, spells := cutRelationKey(pat, rec.Label)
		isKey := spells && reference.Name == rec.Label && jomini.MatchKeyPath(keyPath, rec.Path)
		isRef := pat == "" &&
			(len(row.Item.Targets) == 0 || slices.Contains(row.Item.Targets, reference.Database)) &&
			jomini.MatchKeyPath(keyPath, keys)
		if isKey || isRef {
			return pos + 1
		}
	}

	return 0
}

func (c *collector) spellRelations(
	tree *jomini.Tree, stmt, holder int32, rec *lang.Record,
) []Occurrence {
	rows := c.listRelationRows(rec.Database)
	isNamed := slices.ContainsFunc(rec.References, func(ref lang.Reference) bool {
		return ref.Name == rec.Label
	})
	if len(rows) == 0 || isNamed {
		return nil
	}

	db := c.schema.Databases[rec.Database]
	var spelled []Occurrence
	var targets []string
	keySpan := tree.Statements[stmt].Key
	for _, pos := range rows {
		row := db.Facts.Relations[pos]
		keyPath, pat := splitRelationField(row)
		name, ok := cutRelationKey(pat, rec.Label)
		if !ok || !jomini.MatchKeyPath(keyPath, rec.Path) {
			continue
		}

		start := keySpan.Start + strings.IndexByte(pat, '*')
		span := jomini.Span{Start: start, End: start + len(name)}
		for _, target := range row.Item.Targets {
			if slices.Contains(targets, target) {
				continue
			}

			occ := c.index.makeOccurrence(RoleRefers, target, name, span)
			occ.Line = int32(tree.Lines.ToPosition(keySpan.Start).Line)
			occ.Parent, occ.Statement, occ.Relation = holder, stmt, pos+1
			spelled = append(spelled, occ)
			targets = append(targets, target)
		}
	}

	return spelled
}

func listRecordKeyPath(rec *lang.Record) []string {
	if rec.Label == "" {
		return rec.Path
	}

	return slices.Concat(rec.Path, []string{rec.Label})
}
