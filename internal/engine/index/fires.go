package index

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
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

		return target == nil || target.Facts.Kind != lang.KindDecision ||
			slices.Contains(c.schema.GameRow().DecisionEffects, eff.Label)
	}

	holder := c.schema.Databases[rec.Database]
	if holder == nil {
		return false
	}

	if holder.Facts.Kind == lang.KindOnAction {
		return true
	}

	if len(holder.Facts.Fires) == 0 {
		return false
	}

	keys := listRecordKeyPath(rec)

	return slices.ContainsFunc(holder.Facts.Fires, func(kp string) bool {
		return jomini.MatchKeyPath(strings.ReplaceAll(kp, "any number", jomini.NumberKey), keys)
	})
}

func isEffectRecord(rec *lang.Record, effectsDB string) bool {
	return (rec.Symbol != nil && rec.Symbol.Database == lang.EffectsDatabase) ||
		slices.ContainsFunc(rec.References, func(ref lang.Reference) bool {
			return ref.Database == effectsDB || ref.Database == lang.AnyCall
		})
}
