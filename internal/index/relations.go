package index

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
)

// RelationKind names what ties two definitions together other than a firing.
type RelationKind string

// RelationKind constants matching facts YAML relations rows.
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
			row, ok := i.findRelationSpec(schema, refSite)
			if !ok || !matchesRelationKind(row, kinds) {
				continue
			}

			if winner, kept := i.FindKeptLocal(schema, i.resolveRelated(row, refSite), refSite.File); kept {
				relations = append(relations, makeRelation(row, definition, winner.Site, refSite))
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

	for _, row := range schema.Relations {
		if !matchesRelationKind(row, kinds) {
			continue
		}

		isWriter, isTarget := row.Database == ref.Database, row.Target == ref.Database
		switch {
		case row.Named && isWriter:
			if winner, ok := i.FindKept(schema, lang.Reference{Database: row.Target, Name: ref.Name}); ok {
				relations = append(relations, makeRelation(row, definition, winner.Site, definition))
			}

		case row.Named && isTarget:
			if winner, ok := i.FindKept(schema, lang.Reference{Database: row.Database, Name: ref.Name}); ok {
				relations = append(relations, makeRelation(row, winner.Site, definition, winner.Site))
			}

		case row.Nested && isWriter && isNested && i.ToReference(parent).Database == row.Target:
			if winner, ok := i.FindKeptLocal(schema, i.ToReference(parent), parent.File); ok {
				relations = append(relations, makeRelation(row, definition, winner.Site, definition))
			}

		case row.Nested && isTarget:
			for _, written := range copies {
				for _, held := range i.listHeld(written, RoleDefines) {
					if i.ToReference(held).Database == row.Database {
						relations = append(relations, makeRelation(row, held, definition, held))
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
	for _, row := range schema.Relations {
		if row.Pattern != "" && row.Target == ref.Database && schema.ModifierTypes != "" {
			key := strings.Replace(row.Pattern, "%s", ref.Name, 1)
			refs = slices.Concat(refs, i.ListReferencesTo(schema, schema.ModifierTypes, key))
		}
	}

	var relations []Relation
	counted := make(map[string]int)
	writers := make(map[Site]bool)

	for _, refSite := range refs {
		row, ok := i.findRelationSpec(schema, refSite)
		if !ok || !matchesRelationKind(row, kinds) {
			continue
		}

		parent, nested := i.FindDefinition(refSite)
		if !nested || i.resolveRelated(row, refSite).ToID() != ref.ToID() {
			continue
		}

		holder := i.ToReference(parent)
		winner, kept := i.FindKeptLocal(schema, holder, parent.File)
		if !kept || !i.isActing(winner, parent) || (row.Counted && writers[winner.Site]) {
			continue
		}

		rel := makeRelation(row, winner.Site, definition, refSite)
		pos, isCounted := counted[holder.Database]
		switch {
		case row.Counted && isCounted:
			relations[pos].Count++
		case row.Counted:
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
	row, ok := i.findRelationSpec(schema, refSite)

	return ok && row.Pattern != "" && i.ToReference(refSite).Database == row.Target
}

func (i *Index) findRelationSpec(schema *lang.Schema, refSite Site) (lang.RelationRow, bool) {
	relOrd := int(i.Occurrence(refSite).Relation)
	if relOrd == 0 || schema == nil || relOrd > len(schema.Relations) {
		return lang.RelationRow{}, false
	}

	return schema.Relations[relOrd-1], true
}

func (i *Index) resolveRelated(row lang.RelationRow, refSite Site) lang.Reference {
	ref := i.ToReference(refSite)
	if name, ok := cutRelationKey(row.Pattern, ref.Name); ok && ref.Database != row.Target {
		return lang.Reference{Database: row.Target, Name: name}
	}

	return ref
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

func matchesRelationKind(row lang.RelationRow, kinds []RelationKind) bool {
	return len(kinds) == 0 || slices.Contains(kinds, RelationKind(row.Relation))
}

func makeRelation(row lang.RelationRow, writer, named, refSite Site) Relation {
	rel := Relation{
		Source:    writer,
		Target:    named,
		Kind:      RelationKind(row.Relation),
		Reference: refSite,
		AmountKey: row.AmountKey,
		Share:     row.Share,
	}
	if row.Backward {
		rel.Source, rel.Target = named, writer
	}

	return rel
}

func cutRelationKey(tmpl, key string) (string, bool) {
	prefix, suffix, _ := strings.Cut(tmpl, "%s")
	fits := tmpl != "" && len(key) > len(prefix)+len(suffix) &&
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
	for pos, row := range c.schema.Relations {
		if pos < 254 && row.Database == database && !row.Nested && !row.Named {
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

	keys := listRecordKeyPath(rec)
	for _, pos := range rows {
		row := c.schema.Relations[pos]
		_, spells := cutRelationKey(row.Pattern, rec.Label)
		isKey := spells && reference.Name == rec.Label && jomini.MatchKeyPath(row.KeyPath, rec.Path)
		isRef := row.Pattern == "" && (row.Target == "" || row.Target == reference.Database) &&
			jomini.MatchKeyPath(row.KeyPath, keys)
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

	var spelled []Occurrence
	var targets []string
	keySpan := tree.Statements[stmt].Key
	for _, pos := range rows {
		row := c.schema.Relations[pos]
		name, ok := cutRelationKey(row.Pattern, rec.Label)
		if !ok || slices.Contains(targets, row.Target) || !jomini.MatchKeyPath(row.KeyPath, rec.Path) {
			continue
		}

		start := keySpan.Start + strings.Index(row.Pattern, "%s")
		span := jomini.Span{Start: start, End: start + len(name)}
		occ := c.index.makeOccurrence(RoleRefers, row.Target, name, span)
		occ.Line = int32(tree.Lines.ToPosition(keySpan.Start).Line)
		occ.Parent, occ.Statement, occ.Relation = holder, stmt, pos+1
		spelled = append(spelled, occ)
		targets = append(targets, row.Target)
	}

	return spelled
}

func listRecordKeyPath(rec *lang.Record) []string {
	if rec.Label == "" {
		return rec.Path
	}

	return slices.Concat(rec.Path, []string{rec.Label})
}
