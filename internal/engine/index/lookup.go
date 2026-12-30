package index

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/engine/lang"
)

// Resolve returns all non-local definition sites matching reference in load order.
func (i *Index) Resolve(schema *lang.Schema, reference lang.Reference) []Site {
	return i.ResolveLocal(schema, reference, -1)
}

// ResolveLocal returns definition sites matching reference, including file-local definitions in
// file (or none when file is -1).
func (i *Index) ResolveLocal(schema *lang.Schema, reference lang.Reference, file int32) []Site {
	var sites []Site
	if reference.Database != "" {
		for _, callee := range ListCallees(schema, i.resolveAlias(schema, reference, file)) {
			sites = append(sites, i.listDefining(schema, callee.Database, callee.Name, file)...)
		}

		return sites
	}

	databases := i.ListDatabases(reference.Name)
	slices.Sort(databases)
	for _, database := range databases {
		sites = append(sites, i.listDefining(schema, database, reference.Name, file)...)
	}

	return sites
}

// resolveAlias returns reference in the database that defines its name as a second name, as a trait
// group is of traits, or reference itself where its own database defines it.
func (i *Index) resolveAlias(
	schema *lang.Schema, reference lang.Reference, file int32,
) lang.Reference {
	if schema == nil {
		return reference
	}

	db := schema.Databases[reference.Database]
	if db == nil || len(db.AliasedBy) == 0 ||
		len(i.listDefining(schema, db.Name, reference.Name, file)) > 0 {
		return reference
	}

	for _, database := range db.AliasedBy {
		if len(i.listDefining(schema, database, reference.Name, file)) > 0 {
			reference.Database = database

			break
		}
	}

	return reference
}

// ListCallees expands an AnyCall reference across all callable script databases in sorted order.
func ListCallees(schema *lang.Schema, reference lang.Reference) []lang.Reference {
	if reference.Database != lang.AnyCall {
		return []lang.Reference{reference}
	}

	if schema == nil {
		return nil
	}

	callees := make([]lang.Reference, len(schema.CallableDatabases))
	for pos, database := range schema.CallableDatabases {
		callees[pos] = lang.Reference{
			Database: database,
			Name:     reference.Name,
			Span:     reference.Span,
		}
	}

	return callees
}

// ListDatabases returns every database containing a definition of name.
func (i *Index) ListDatabases(name string) []string {
	var databases []string
	for _, database := range i.Databases.Texts {
		if database != "" && len(i.listPosting(toRole(database), database, name)) > 0 {
			databases = append(databases, database)
		}
	}

	return databases
}

// ListReferencesTo returns every reference site naming key in database in load order, including
// untyped AnyCall invocations for callable databases, and what a second name is written for.
func (i *Index) ListReferencesTo(schema *lang.Schema, database, name string) []Site {
	refs := i.listPosting(RoleRefers, database, name)
	if schema == nil {
		return refs
	}

	var others []Site
	if slices.Contains(schema.CallableDatabases, database) {
		others = i.listPosting(RoleRefers, lang.AnyCall, name)
	}

	if db := schema.Databases[database]; db != nil && db.Facts.SecondKeysOf != "" {
		named := db.Facts.SecondKeysOf
		if len(i.listPosting(toRole(named), named, name)) == 0 {
			others = slices.Concat(others, i.listPosting(RoleRefers, named, name))
		}
	}

	if len(others) == 0 {
		return refs
	}

	return slices.SortedFunc(slices.Values(slices.Concat(refs, others)), compareSites)
}

// CountReferencesTo returns how many direct reference occurrences target name in database.
func (i *Index) CountReferencesTo(database, name string) int {
	return len(i.listPosting(RoleRefers, database, name))
}

func (i *Index) isReferencedByGame(schema *lang.Schema, database, name string) bool {
	return len(cmp.Or(i.install, i).ListReferencesTo(schema, database, name)) > 0
}

// ListDefinitions returns every definition site in database in load order.
func (i *Index) ListDefinitions(database string) []Site {
	var sites []Site
	if i.install != nil {
		sites = i.install.ListDefinitions(database)
	}

	ordinal, ok := i.Databases.Lookup(database)
	if !ok {
		return sites
	}

	var own []Site
	for _, postings := range i.postings[Posting{Role: toRole(database), Database: uint16(ordinal)}] {
		own = append(own, i.narrowSites(postings)...)
	}

	slices.SortFunc(own, compareSites)

	return append(sites, own...)
}

// ListDefinedKeys returns sorted defined keys per database for i's own files, paired with combined
// script statement hashes.
func (i *Index) ListDefinedKeys() (map[string][]string, map[string][]uint32) {
	hashed := make(map[string]map[string]uint32)
	for posting, names := range i.postings {
		database := i.Databases.Texts[posting.Database]
		if posting.Role != toRole(database) {
			continue
		}

		for nameOrd, sites := range names {
			own := i.narrowSites(sites)
			if len(own) == 0 {
				continue
			}

			hash := hashOffset
			for _, site := range own {
				hash = (hash ^ i.Occurrence(site).Hash) * hashPrime
			}

			if slices.ContainsFunc(own, func(site Site) bool { return i.Occurrence(site).Hash == 0 }) {
				hash = 0
			}

			if hashed[database] == nil {
				hashed[database] = make(map[string]uint32)
			}

			hashed[database][i.Names.Texts[nameOrd]] = hash
		}
	}

	keys := make(map[string][]string, len(hashed))
	hashes := make(map[string][]uint32, len(hashed))
	for database, names := range hashed {
		keys[database] = slices.Sorted(maps.Keys(names))
		for _, name := range keys[database] {
			hashes[database] = append(hashes[database], names[name])
		}
	}

	return keys, hashes
}

// ListLocalizations returns every localization entry site with key across languages in load order.
func (i *Index) ListLocalizations(key string) []Site {
	return i.listPosting(RoleLocalizes, lang.LocalizationDatabase, key)
}

// ListKeys returns up to limit localization keys matching text by case-insensitive prefix or
// substring in languages, and reports whether the limit was reached.
func (i *Index) ListKeys(languages []string, text string, limit int) ([]string, bool) {
	dbOrd, ok := i.Databases.Lookup(lang.LocalizationDatabase)
	if !ok {
		return nil, false
	}

	posting := Posting{Role: RoleLocalizes, Database: uint16(dbOrd)}
	lower := strings.ToLower(text)
	isWritten := func(nameOrd uint32) bool {
		return slices.ContainsFunc(i.listKey(posting, nameOrd), func(site Site) bool {
			return i.IsLoaded(site.File) && slices.Contains(languages, i.Language(site))
		})
	}

	var starting, containing []string
	if nameOrd, ok := i.Names.Lookup(text); ok && isWritten(nameOrd) {
		starting = append(starting, text)
	}

	for nameOrd, key := range i.Names.Texts {
		if len(starting) == limit {
			break
		}

		folded := strings.ToLower(key)
		starts := strings.HasPrefix(folded, lower)
		if key == text || (!starts && (len(starting)+len(containing) >= limit || !strings.Contains(folded, lower))) {
			continue
		}

		if !isWritten(uint32(nameOrd)) {
			continue
		}

		if starts {
			starting = append(starting, key)
		} else {
			containing = append(containing, key)
		}
	}

	keys := slices.Concat(starting, containing)

	return keys[:min(len(keys), limit)], len(keys) >= limit
}

// ListNamed returns sites of role whose names rank >= 0, ordered by lowest rank first and mod
// files before install files.
func (i *Index) ListNamed(role Role, rank func(name string) int) []Site {
	type rankedSite struct {
		site  Site
		rank  int
		order int
	}

	var matches []rankedSite
	ranks := make(map[uint32]int)
	for order, idx := range []*Index{i, i.install} {
		if idx == nil {
			continue
		}

		for posting, names := range idx.postings {
			if posting.Role != role {
				continue
			}

			for nameOrd, sites := range names {
				if _, ok := ranks[nameOrd]; !ok {
					ranks[nameOrd] = rank(i.Names.Texts[nameOrd])
				}

				if ranks[nameOrd] < 0 {
					continue
				}

				for _, site := range i.narrowSites(sites) {
					matches = append(matches, rankedSite{
						site:  site,
						rank:  ranks[nameOrd],
						order: order,
					})
				}
			}
		}
	}

	slices.SortFunc(matches, func(a, b rankedSite) int {
		return cmp.Or(
			cmp.Compare(a.rank, b.rank),
			cmp.Compare(a.order, b.order),
			compareSites(a.site, b.site),
		)
	})

	sites := make([]Site, len(matches))
	for pos, found := range matches {
		sites[pos] = found.site
	}

	return sites
}

// FindDefinition returns the enclosing definition site for site, or false at top level.
func (i *Index) FindDefinition(site Site) (Site, bool) {
	parent := i.Occurrence(site).Parent

	return Site{File: site.File, Occurrence: parent}, parent >= 0
}

// ToReference returns the database and key written at site.
func (i *Index) ToReference(site Site) lang.Reference {
	occ := i.Occurrence(site)

	return lang.Reference{
		Database: i.Databases.Texts[occ.Database],
		Name:     i.Names.Texts[occ.Name],
	}
}

// FindTextKey returns the localization key written directly on definition for TitleKey or
// DescriptionKey, or false if absent.
func (i *Index) FindTextKey(definition Site, key string) (string, bool) {
	for _, site := range i.ListReferences(definition) {
		occ := i.Occurrence(site)
		if (key == lang.TitleKey && occ.Titles) || (key == lang.DescriptionKey && occ.Describes) {
			return i.Names.Texts[occ.Name], true
		}
	}

	return "", false
}

// CountDefinitions counts own definitions in file grouped by database.
func (i *Index) CountDefinitions(file int32) map[string]int {
	counts := make(map[string]int)
	for _, occ := range i.Occurrences[file] {
		if occ.Own {
			counts[i.Databases.Texts[occ.Database]]++
		}
	}

	return counts
}

func (i *Index) listDefining(schema *lang.Schema, database, name string, file int32) []Site {
	return withoutSites(i.listPosting(toRole(database), database, name), func(site Site) bool {
		return (i.Occurrence(site).Local && site.File != file) || !i.reachesSetup(schema, database, site, file)
	})
}

func toRole(database string) Role {
	if database == lang.LocalizationDatabase {
		return RoleLocalizes
	}

	return RoleDefines
}

func (i *Index) listPosting(role Role, database, name string) []Site {
	dbOrd, ok := i.Databases.Lookup(database)
	if !ok {
		return nil
	}

	nameOrd, ok := i.Names.Lookup(i.ToCaseless(database, name))
	if !ok {
		return nil
	}

	return i.listKey(Posting{Role: role, Database: uint16(dbOrd)}, nameOrd)
}

func (i *Index) listKey(posting Posting, name uint32) []Site {
	own := i.narrowSites(i.postings[posting][name])
	if i.install == nil {
		return own
	}

	installSites := i.install.listKey(posting, name)
	switch {
	case len(installSites) == 0:
		return own
	case len(own) == 0:
		return installSites
	default:
		return slices.Concat(installSites, own)
	}
}

func (i *Index) narrowSites(sites []Site) []Site {
	return withoutSites(sites, func(site Site) bool { return !i.Covers(site.File) })
}

func withoutSites(sites []Site, drop func(Site) bool) []Site {
	if !slices.ContainsFunc(sites, drop) {
		return sites
	}

	return slices.DeleteFunc(slices.Clone(sites), drop)
}

func compareSites(first, second Site) int {
	return cmp.Or(
		cmp.Compare(first.File, second.File),
		cmp.Compare(first.Occurrence, second.Occurrence),
	)
}

func (i *Index) buildPostings() {
	counts := make(map[Posting]map[uint32]int)
	total := 0
	for file := int(i.countInstallFiles()); file < len(i.Occurrences); file++ {
		for _, occ := range i.Occurrences[file] {
			posting := Posting{Role: occ.Role, Database: occ.Database}
			if counts[posting] == nil {
				counts[posting] = make(map[uint32]int)
			}

			counts[posting][occ.Name]++
			total++
		}
	}

	arena := make([]Site, total)
	cursor := 0
	i.postings = make(map[Posting]map[uint32][]Site, len(counts))
	for posting, byName := range counts {
		group := make(map[uint32][]Site, len(byName))
		for nameOrd, count := range byName {
			group[nameOrd] = arena[cursor : cursor : cursor+count]
			cursor += count
		}

		i.postings[posting] = group
	}

	for file := int(i.countInstallFiles()); file < len(i.Occurrences); file++ {
		for pos, occ := range i.Occurrences[file] {
			posting := Posting{Role: occ.Role, Database: occ.Database}
			site := Site{File: int32(file), Occurrence: int32(pos)}
			i.postings[posting][occ.Name] = append(i.postings[posting][occ.Name], site)
		}
	}

	i.winners = &sync.Map{}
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

// LookupDefine returns the winning value of key under group in common/defines, or "".
func (i *Index) LookupDefine(schema *lang.Schema, group, key string) string {
	ref := lang.Reference{
		Database: lang.DefinesDatabase,
		Name:     schema.JoinNested(lang.DefinesDatabase, group, key),
	}
	winner, ok := i.FindKept(schema, ref)
	if !ok {
		return ""
	}

	return i.Text(winner.Site)
}
