package index

import (
	"slices"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
)

// Fire records one definition firing another through Reference and any intermediate scripted
// effects in Via.
type Fire struct {
	Source    Site   `json:"source"`
	Target    Site   `json:"target"`
	Reference Site   `json:"reference"`
	Via       []Site `json:"via,omitempty"`
}

type fireWalk struct {
	index  *Index
	schema *lang.Schema
	start  Site
	follow bool
	open   map[Site]bool
	fires  []Fire
}

// ListFires returns the events, on_actions and decisions fired by site, following intermediate
// scripted effects when follow is true.
func (i *Index) ListFires(schema *lang.Schema, site Site, follow bool) []Fire {
	walk := &fireWalk{
		index:  i,
		schema: schema,
		start:  site,
		follow: follow,
		open:   make(map[Site]bool),
	}
	walk.forward(site, nil)

	return walk.fires
}

// ListFiredBy returns the definitions that fire site, following intermediate scripted effects when
// follow is true.
func (i *Index) ListFiredBy(schema *lang.Schema, site Site, follow bool) []Fire {
	if !slices.Contains(schema.FireDatabases, i.ToReference(site).Database) {
		return nil
	}

	walk := &fireWalk{
		index:  i,
		schema: schema,
		start:  site,
		follow: follow,
		open:   make(map[Site]bool),
	}
	walk.backward(site, nil, Site{})

	return walk.fires
}

func (f *fireWalk) forward(current Site, effects []Site) {
	f.open[current] = true
	defer delete(f.open, current)

	for _, refSite := range f.index.ListReferences(current) {
		if f.index.Occurrence(refSite).Firing == 0 {
			continue
		}

		for _, ref := range ListCallees(f.schema, f.index.ToReference(refSite)) {
			targeted := slices.Contains(f.schema.FireDatabases, ref.Database)
			if !targeted && (!f.follow || ref.Database != f.schema.Effects) {
				continue
			}

			for _, target := range f.index.ListActing(f.schema, ref, refSite.File) {
				switch {
				case targeted:
					f.fires = append(f.fires, Fire{
						Source:    f.start,
						Target:    target,
						Reference: refSite,
						Via:       effects,
					})

				case !f.open[target]:
					f.forward(target, append(slices.Clone(effects), target))
				}
			}
		}
	}
}

func (f *fireWalk) backward(current Site, effects []Site, startRef Site) {
	f.open[current] = true
	defer delete(f.open, current)

	ref := f.index.ToReference(current)
	winner, ok := f.index.FindKeptLocal(f.schema, ref, current.File)
	if !ok || !f.index.isActing(winner, current) {
		return
	}

	for _, referrer := range f.index.ListReferencesTo(f.schema, ref.Database, ref.Name) {
		parent, nested := f.index.FindDefinition(referrer)
		if !nested || f.index.Occurrence(referrer).Firing == 0 {
			continue
		}

		nextRef := startRef
		if current == f.start {
			nextRef = referrer
		}

		holder := f.index.ToReference(parent)
		switch {
		case holder.Database != f.schema.Effects || !f.follow:
			holderWinner, holderOK := f.index.FindKeptLocal(f.schema, holder, parent.File)
			if !holderOK || !f.index.isActing(holderWinner, parent) {
				continue
			}

			source := holderWinner.Site
			if holderWinner.Reason == lang.ReasonUnsettled {
				source = parent
			}

			f.fires = append(f.fires, Fire{
				Source:    source,
				Target:    f.start,
				Reference: nextRef,
				Via:       effects,
			})

		case !f.open[parent]:
			f.backward(parent, slices.Insert(slices.Clone(effects), 0, parent), nextRef)
		}
	}
}

// ListReferences returns all reference sites directly inside definition in source order.
func (i *Index) ListReferences(definition Site) []Site {
	return i.listHeld(definition, RoleRefers)
}

// ListPictures returns all reference sites inside definition of pictureKind, placing trigger-
// guarded ones after unguarded ones.
func (i *Index) ListPictures(definition Site, pictureKind lang.PictureKind) []Site {
	return i.listGuardedLast(definition, func(occ Occurrence) bool {
		return occ.Picture == pictureKind
	})
}

// ListFiles returns all file reference sites inside definition, placing trigger-guarded ones after
// unguarded ones.
func (i *Index) ListFiles(definition Site) []Site {
	return i.listGuardedLast(definition, func(occ Occurrence) bool {
		return i.Databases.Texts[occ.Database] == lang.FilesDatabase
	})
}

func (i *Index) listGuardedLast(definition Site, test func(Occurrence) bool) []Site {
	var open, guarded []Site
	for _, site := range i.listHeld(definition, RoleRefers) {
		switch occ := i.Occurrence(site); {
		case !test(occ):
		case occ.Conditional:
			guarded = append(guarded, site)
		default:
			open = append(open, site)
		}
	}

	return append(open, guarded...)
}

// ListActing returns all active copies of reference seen from file.
func (i *Index) ListActing(schema *lang.Schema, reference lang.Reference, file int32) []Site {
	winner, ok := i.FindKeptLocal(schema, reference, file)
	if !ok {
		return nil
	}

	return slices.DeleteFunc(i.ResolveLocal(schema, reference, file), func(site Site) bool {
		return !i.isActing(winner, site)
	})
}

func (i *Index) isActing(winner Winner, site Site) bool {
	status := i.ResolveSite(winner, site)

	return status.Kept || status.Reason == lang.ReasonUnsettled
}

func (c *collector) countFiring(
	tree *jomini.Tree, stmt int32, rec *lang.Record, reference lang.Reference,
) uint8 {
	if !c.isFiring(rec, reference) {
		return 0
	}

	effects, blocks := c.schema.Effects, uint8(1)
	for blocks < 255 {
		current, parent := tree.Statements[stmt], rec.Parent
		isField := parent != nil && isEffectRecord(parent, effects) && !isEffectRecord(rec, effects)
		isHeld := current.IsListed() || current.KeyClass.IsNumberKey() || isField
		if current.Parent == 0 || parent == nil || !isHeld {
			break
		}

		stmt, rec, blocks = current.Parent, parent, blocks+1
	}

	return blocks
}

func (c *collector) isFiring(rec *lang.Record, reference lang.Reference) bool {
	if rec.Conditional || rec.Preview || rec.Category == lang.CategoryEventTarget {
		return false
	}

	eff := rec
	if !isEffectRecord(eff, c.schema.Effects) {
		eff = rec.Parent
	}

	if eff != nil && isEffectRecord(eff, c.schema.Effects) {
		target := c.schema.Databases[reference.Database]

		return target == nil || target.Rule.Kind != lang.KindDecision ||
			slices.Contains(c.schema.GameRow().DecisionEffects, eff.Label)
	}

	if holder := c.schema.Databases[rec.Database]; holder != nil && holder.Rule.Kind == lang.KindOnAction {
		return true
	}

	keyPaths := c.schema.FiringFields[rec.Database]
	if len(keyPaths) == 0 {
		return false
	}

	keys := listRecordKeyPath(rec)

	return slices.ContainsFunc(keyPaths, func(kp string) bool {
		return jomini.MatchKeyPath(kp, keys)
	})
}

func isEffectRecord(rec *lang.Record, effectsDB string) bool {
	return (rec.Symbol != nil && rec.Symbol.Database == lang.EffectsDatabase) ||
		slices.ContainsFunc(rec.References, func(ref lang.Reference) bool {
			return ref.Database == effectsDB || ref.Database == lang.AnyCall
		})
}
