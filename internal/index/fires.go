// fires.go lists which definitions fire which: an event, an on_action or a
// decision that triggers another, directly or through the scripted effects
// between them.

package index

import (
	"slices"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
)

// Fire is one firing: one definition fires another, through the reference
// that names it and the scripted effects the firing passes through.
type Fire struct {
	Source Site `json:"source"`
	Target Site `json:"target"`

	// Use is the reference that names the target, beside which a delay is
	// written.
	Use Site `json:"use"`

	// Via holds the scripted effects entered between the two, in order.
	Via []Site `json:"via,omitempty"`
}

// fireWalk is one walk along the firings from one definition, through the
// scripted effects between if asked. The definitions on the way are kept
// open, so effects that call each other end the walk.
type fireWalk struct {
	index  *Index
	schema *lang.Schema

	start Site

	// follow is set for a walk that goes through scripted effects.
	follow bool

	open map[Site]bool

	fires []Fire
}

// ListFires returns the events, on_actions and decisions a definition fires,
// through its scripted effects if asked. It returns nil if it fires nothing.
func (i *Index) ListFires(schema *lang.Schema, site Site, follow bool) []Fire {
	walk := &fireWalk{index: i, schema: schema, start: site, follow: follow, open: map[Site]bool{}}
	walk.forward(site, nil)

	return walk.fires
}

// ListFiredBy returns the definitions that fire a definition, through
// scripted effects if asked. It returns nil if nothing fires it.
func (i *Index) ListFiredBy(schema *lang.Schema, site Site, follow bool) []Fire {
	if !slices.Contains(schema.FireDatabases, i.ToReference(site).Database) {
		return nil
	}

	walk := &fireWalk{index: i, schema: schema, start: site, follow: follow, open: map[Site]bool{}}
	walk.backward(site, nil, Site{})

	return walk.fires
}

// forward adds what a definition fires, and goes on into each scripted effect
// it calls where the walk follows them.
func (f *fireWalk) forward(current Site, effects []Site) {
	f.open[current] = true
	defer delete(f.open, current)

	for _, use := range f.index.ListReferences(current) {
		if f.index.Occurrence(use).Firing == 0 {
			continue
		}

		for _, reference := range ListCallees(f.index.ToReference(use)) {
			targeted := slices.Contains(f.schema.FireDatabases, reference.Database)
			if !targeted && (!f.follow || reference.Database != f.schema.Effects) {
				continue
			}

			for _, target := range f.index.ListActing(f.schema, reference, use.File) {
				switch {
				case targeted:
					f.fires = append(f.fires, Fire{Source: f.start, Target: target, Use: use, Via: effects})
				case !f.open[target]:
					f.forward(target, append(slices.Clone(effects), target))
				}
			}
		}
	}
}

// backward adds what fires a definition, and goes on back from each scripted
// effect that fires it where the walk follows them. The given use is the
// reference that names the start, found at the first step.
func (f *fireWalk) backward(current Site, effects []Site, use Site) {
	f.open[current] = true
	defer delete(f.open, current)

	// Only a definition that acts is called by name.
	reference := f.index.ToReference(current)
	if winner, ok := f.index.FindKeptLocal(f.schema, reference, current.File); !ok || !f.index.isActing(winner, current) {
		return
	}

	for _, referrer := range f.index.ListUses(reference.Database, reference.Name) {
		parent, nested := f.index.FindDefinition(referrer)
		if !nested || f.index.Occurrence(referrer).Firing == 0 {
			continue
		}

		startUse := use
		if current == f.start {
			startUse = referrer
		}

		holder := f.index.ToReference(parent)
		switch {
		case holder.Database != f.schema.Effects || !f.follow:
			// A firer the game drops fires nothing, and a merged one stands as
			// the definition the game keeps.
			winner, ok := f.index.FindKeptLocal(f.schema, holder, parent.File)
			if !ok || !f.index.isActing(winner, parent) {
				continue
			}

			source := winner.Site
			if winner.Reason == lang.ReasonUnsettled {
				source = parent
			}

			f.fires = append(f.fires, Fire{Source: source, Target: f.start, Use: startUse, Via: effects})

		case !f.open[parent]:
			f.backward(parent, slices.Insert(slices.Clone(effects), 0, parent), startUse)
		}
	}
}

// ListReferences returns the references that sit directly inside a
// definition, in source order. They follow it without a break, so the list
// ends at the first occurrence outside it.
func (i *Index) ListReferences(definition Site) []Site {
	return i.listHeld(definition, RoleRefers)
}

// ListArt returns the references inside a definition that lead to the given
// art of it, in source order, those a trigger guards after the rest.
func (i *Index) ListArt(definition Site, art lang.Art) []Site {
	return i.listGuardedLast(definition, func(occurrence Occurrence) bool { return occurrence.Art == art })
}

// ListFiles returns the references to files inside a definition, in source
// order, those a trigger guards after the rest.
func (i *Index) ListFiles(definition Site) []Site {
	return i.listGuardedLast(definition, func(occurrence Occurrence) bool {
		return i.Databases.Texts[occurrence.Database] == lang.File
	})
}

// listGuardedLast returns the references inside a definition that pass a
// test, in source order, those a trigger guards after the rest.
func (i *Index) listGuardedLast(definition Site, test func(Occurrence) bool) []Site {
	var open, guarded []Site
	for _, site := range i.listHeld(definition, RoleRefers) {
		switch occurrence := i.Occurrence(site); {
		case !test(occurrence):
		case occurrence.Conditional:
			guarded = append(guarded, site)
		default:
			open = append(open, site)
		}
	}

	return append(open, guarded...)
}

// ListActing returns the copies of a name that a reference in a file reaches.
// It returns none if the game keeps none.
func (i *Index) ListActing(schema *lang.Schema, reference lang.Reference, file int32) []Site {
	winner, ok := i.FindKeptLocal(schema, reference, file)
	if !ok {
		return nil
	}

	return slices.DeleteFunc(i.ResolveLocal(reference, file), func(site Site) bool { return !i.isActing(winner, site) })
}

// isActing reports whether a copy of a winner's name takes part in what the
// game runs: the one it keeps, one merged into it, or, where no source says
// which it keeps, any copy in a file it reads.
func (i *Index) isActing(winner Winner, site Site) bool {
	outcome := i.ResolveSite(winner, site)

	return outcome.Kept || outcome.Reason == lang.ReasonUnsettled
}

// firingFields holds, by database, the key paths in its definitions where
// the game runs the event, on_action or decision a name names, as effect
// script would. A row holds for the games its Games lists.
var firingFields = map[string][]lang.KeyReference{
	"council_tasks":        {{Games: []string{game.CK3}, KeyPath: "monthly_on_action"}},
	"schemes/scheme_types": {{Games: []string{game.CK3}, KeyPath: "on_monthly/**"}},
	"defines.define": {
		{Games: []string{game.CK3}, KeyPath: "DEFAULT_HOLDER_INFECTION_EVENT"},
		{Games: []string{game.CK3}, KeyPath: "DEFAULT_LIEGE_INFECTION_EVENT"},
		{Games: []string{game.CK3}, KeyPath: "DEFAULT_REALM_INFECTION_EVENT"},
	},
	"puppets/actions": {{Games: []string{game.CK3}, KeyPath: "decision"}},
	"journal_entries": {
		{Games: []string{game.Vic3}, KeyPath: "on_weekly_pulse/random_events/<number>"},
		{Games: []string{game.Vic3}, KeyPath: "on_weekly_pulse/events"},
		{Games: []string{game.Vic3}, KeyPath: "on_monthly_pulse/random_events/<number>"},
		{Games: []string{game.Vic3}, KeyPath: "on_monthly_pulse/events"},
		{Games: []string{game.Vic3}, KeyPath: "on_yearly_pulse/random_events/<number>"},
		{Games: []string{game.Vic3}, KeyPath: "on_yearly_pulse/events"},
	},
}

// countFiring returns the Firing an occurrence of a reference keeps. It
// climbs from the reference through the blocks that only hold it: a list, a
// numbered branch of a random list, or an effect's own fields.
func (c *collector) countFiring(tree *jomini.Tree, statement int32, context *lang.Context, reference lang.Reference) uint8 {
	if !c.isFiring(context, reference) {
		return 0
	}

	effects, blocks := c.schema.Effects, uint8(1)
	for blocks < 255 {
		current, parent := tree.Statements[statement], context.Parent
		isField := parent != nil && isEffect(parent, effects) && !isEffect(context, effects)
		isHeld := current.IsListed() || current.KeyClass.IsNumberKey() || isField
		if current.Parent == 0 || parent == nil || !isHeld {
			break
		}

		statement, context, blocks = current.Parent, parent, blocks+1
	}

	return blocks
}

// isFiring reports whether a reference fires the event, on_action or decision
// it names.
func (c *collector) isFiring(context *lang.Context, reference lang.Reference) bool {
	if context.Conditional || context.Preview || context.Category == lang.CategoryLink {
		return false
	}

	effect := context
	if !isEffect(effect, c.schema.Effects) {
		effect = context.Parent
	}

	if effect != nil && isEffect(effect, c.schema.Effects) {
		target := c.schema.Databases[reference.Database]

		return target == nil || target.Declaration.Type != lang.TypeDecision ||
			slices.Contains(c.index.dialect().DecisionEffects, effect.Label)
	}

	if holder := c.schema.Databases[context.Database]; holder != nil && holder.Declaration.Type == lang.TypeOnAction {
		return true
	}

	fields := firingFields[context.Database]
	if len(fields) == 0 {
		return false
	}

	keys := listKeys(context)

	return slices.ContainsFunc(fields, func(field lang.KeyReference) bool {
		return c.index.dialect().Matches(field.Games) && jomini.MatchKeyPath(field.KeyPath, keys)
	})
}

// isEffect reports whether a statement is an effect or a call of a scripted
// effect.
func isEffect(context *lang.Context, effects string) bool {
	return context.Command != nil && context.Command.Database == lang.DumpEffects ||
		slices.ContainsFunc(context.References, func(reference lang.Reference) bool {
			return reference.Database == effects || reference.Database == lang.AnyCall
		})
}
