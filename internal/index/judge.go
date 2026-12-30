package index

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
)

// Cross-file check codes from pmt.yaml.
const (
	CheckUnresolved          = "unresolved-reference"
	CheckUnknownLocKey       = "unknown-localization-key"
	CheckLiteralText         = "literal-text"
	CheckUnknownTextMarkup   = "unknown-text-markup"
	CheckDuplicateLocKey     = "duplicate-localization-key"
	CheckMissingKey          = "missing-key"
	CheckOrphanEntryMode     = "entry-mode-with-nothing-to-change"
	CheckConflictingPriority = "conflicting-priority"
	CheckMissingTitleLoc     = "missing-title-localization"
	CheckUnknownDataFunction = "unknown-data-function"
	CheckMissingBOM          = "missing-byte-order-mark"
)

var (
	certainSource = facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}

	// A data call names a definition of these as a step, though no dump lists it as a function.
	guiStepDBNames = []string{"data_binding", lang.CustomLocalizationDatabase}
)

type documentJudge struct {
	index       *Index
	whole       *Index
	schema      *lang.Schema
	document    lang.Document
	languages   []string
	parse       func(path string) (*jomini.Tree, error)
	position    int32
	diagnostics []jomini.Diagnostic
}

// Judge returns every file-walk and cross-file diagnostic for document, ordered by byte offset.
func (i *Index) Judge(
	schema *lang.Schema, whole *Index, document lang.Document, languages []string,
	parse func(path string) (*jomini.Tree, error),
) []jomini.Diagnostic {
	j := &documentJudge{
		index:     i,
		whole:     whole,
		schema:    schema,
		document:  document,
		languages: languages,
		parse:     parse,
		position:  -1,
	}
	if pos, ok := i.FindFile(document.File.Path); ok {
		j.position = pos
	}

	if document.Entries != nil {
		j.judgeEntries()

		return j.diagnostics
	}

	tree := document.Tree
	for pos := range document.Records {
		stmt, rec := int32(pos), &document.Records[pos]
		if stmt == 0 && rec.Definition == nil {
			continue
		}

		j.judgeRequired(stmt, rec)
		j.judgeReferences(rec)
		if rec.Defines {
			j.judgeDefinition(stmt, rec.Definition)
		}

		val := tree.Statements[stmt].Value
		if document.File.Format == files.FormatGUI && strings.Contains(tree.Text(val), "[") {
			segs := loc.Segments(tree.Unquoted(val), tree.UnquotedSpan(val).Start)
			j.judgeCalls(segs, rec.DataContext)
		}
	}

	j.diagnostics = append(j.diagnostics, document.Diagnostics...)
	slices.SortStableFunc(j.diagnostics, func(a, b jomini.Diagnostic) int {
		return cmp.Compare(a.Span.Start, b.Span.Start)
	})

	return j.diagnostics
}

func (j *documentJudge) add(
	code string, span jomini.Span, src facts.Source, factMap map[string]string, args ...string,
) {
	diag := jomini.MakeDiagnostic(code, span, src, args...)
	diag.Facts = factMap
	j.diagnostics = append(j.diagnostics, diag)
}

func (j *documentJudge) findKept(idx *Index, reference lang.Reference) (Winner, bool) {
	if reference.Database == lang.LocalizationDatabase {
		return idx.FindLocalization(j.schema, reference.Name, j.languages)
	}

	return idx.FindKeptLocal(j.schema, reference, j.position)
}

func (j *documentJudge) judgeRequired(stmt int32, rec *lang.Record) {
	def := rec.Definition
	if !rec.Defines || def.Mode != "" {
		return
	}

	db := j.schema.Databases[def.Database]
	if db == nil || rec.Field != db.Field || rec.Field == nil {
		return
	}

	var missing []string
	for key, field := range rec.Field.Fields {
		isReq := field.Required == lang.RequirementAlways && field.Source.CanAccuse()
		_, written := j.document.Tree.FindChild(stmt, key)
		if isReq && !written && !strings.HasPrefix(key, "<") {
			missing = append(missing, key)
		}
	}

	if len(missing) == 0 {
		return
	}

	ref := lang.Reference{Database: def.Database, Name: def.Name}
	winner, _ := j.findKept(j.index, ref)
	slices.Sort(missing)
	for _, key := range missing {
		if j.isWrittenInMerged(winner, def, key) {
			continue
		}

		factMap := lang.DescribeReference(ref)
		factMap["key"] = key
		src := rec.Field.Fields[key].Source
		j.add(CheckMissingKey, def.Span, src, factMap, def.Name, key)
	}
}

func (j *documentJudge) isWrittenInMerged(winner Winner, def *lang.Copy, key string) bool {
	mergesOwn := false
	for _, site := range winner.Merged {
		if site.File == j.position {
			mergesOwn = true

			continue
		}

		occ := j.index.Occurrence(site)
		tree, err := j.parse(j.index.File(site).Path)
		if err != nil || int(occ.Statement) >= len(tree.Statements) {
			continue
		}

		if _, written := tree.FindChild(occ.Statement, key); written {
			return true
		}
	}

	if !mergesOwn {
		return false
	}

	for pos := range j.document.Records {
		rec := &j.document.Records[pos]
		other := rec.Definition
		if !rec.Defines || other == def || other.Database != def.Database || other.Name != def.Name {
			continue
		}

		if _, written := j.document.Tree.FindChild(other.Statement, key); written {
			return true
		}
	}

	return false
}

func (j *documentJudge) judgeReferences(rec *lang.Record) {
	if rec.Label == lang.TitleKey && rec.Parent != nil && rec.Parent.Defines {
		return
	}

	j.judgeMissing(rec.References)
}

func (j *documentJudge) judgeMissing(references []lang.Reference) {
	for pos, ref := range references {
		atSpan := func(other lang.Reference) bool { return other.Span == ref.Span }
		if slices.ContainsFunc(references[:pos], atSpan) {
			continue
		}

		sameSpan := slices.DeleteFunc(slices.Clone(references[pos:]), func(other lang.Reference) bool {
			return !atSpan(other)
		})
		if slices.ContainsFunc(sameSpan, func(other lang.Reference) bool {
			return other.Inferred || j.isKnown(other)
		}) {
			continue
		}

		var dbPhrases []string
		for _, other := range sameSpan {
			phrase := lang.DescribeDefinition(other.Database, false)
			if !slices.Contains(dbPhrases, phrase) {
				dbPhrases = append(dbPhrases, phrase)
			}
		}

		code := classifyMissingCode(sameSpan)
		joinedDB := lang.JoinList(dbPhrases, "or")
		factMap := map[string]string{"name": ref.Name, "database": joinedDB}

		var diag jomini.Diagnostic
		switch code {
		case CheckUnknownTextMarkup:
			why := "no file declares the " + joinedDB + " " + ref.Name
			factMap["why"] = why
			diag = jomini.MakeDiagnostic(code, ref.Span, certainSource, why)

		case CheckUnknownLocKey, CheckLiteralText:
			diag = jomini.MakeDiagnostic(code, ref.Span, certainSource, ref.Name)

		default:
			var pluralPhrases []string
			for _, other := range sameSpan {
				plural := lang.DescribeDefinition(other.Database, true)
				if !slices.Contains(pluralPhrases, plural) {
					pluralPhrases = append(pluralPhrases, plural)
				}
			}

			diag = jomini.MakeDiagnostic(
				code,
				ref.Span,
				certainSource,
				"the "+lang.JoinList(pluralPhrases, "or"),
				ref.Name,
			)
		}

		diag.Facts = factMap
		if site, ok := j.findElsewhere(sameSpan); ok {
			j.attachElsewhere(&diag, site)
		}

		j.diagnostics = append(j.diagnostics, diag)
	}
}

func classifyMissingCode(sameSpan []lang.Reference) string {
	code := ""
	for pos, ref := range sameSpan {
		kind := CheckUnresolved
		switch {
		case ref.Literal:
			kind = CheckLiteralText
		case ref.Database == lang.LocalizationDatabase:
			kind = CheckUnknownLocKey
		case ref.Database == lang.TextIconDatabase, ref.Database == lang.TextFormattingDatabase:
			kind = CheckUnknownTextMarkup
		}

		if pos > 0 && kind != code {
			return CheckUnresolved
		}

		code = kind
	}

	return code
}

func (j *documentJudge) isKnown(reference lang.Reference) bool {
	if reference.Database == lang.CustomLocalizationDatabase && j.schema.Customs[reference.Name] {
		return true
	}

	if reference.Database == lang.FilesDatabase {
		if _, ok := j.index.FindIcon(j.schema, "", reference.Name); ok {
			return true
		}

		return len(j.index.ListDatabases(reference.Name)) > 0 ||
			j.index.isReferencedByGame(j.schema, reference.Database, reference.Name)
	}

	sites := j.index.ResolveLocal(j.schema, reference, j.position)
	if len(sites) == 0 {
		isSetUp := j.schema.IsSetupDatabase(reference.Database) &&
			len(j.index.listPosting(RoleDefines, reference.Database, reference.Name)) > 0

		return !isSetUp && j.index.isReferencedByGame(j.schema, reference.Database, reference.Name)
	}

	return slices.ContainsFunc(sites, func(site Site) bool {
		file := j.index.File(site)
		loaded, _, ok := j.index.FindLoaded(file.RelativePath)

		return file.FoldedPath == j.document.File.FoldedPath ||
			j.index.IsLoaded(site.File) ||
			(ok && loaded.Origin != j.document.File.Origin)
	})
}

func (j *documentJudge) findElsewhere(sameSpan []lang.Reference) (Site, bool) {
	if j.whole == nil || j.whole == j.index {
		return Site{}, false
	}

	for _, ref := range sameSpan {
		winner, ok := j.findKept(j.whole, ref)
		if ok && j.whole.IsLoaded(winner.Site.File) {
			return winner.Site, true
		}
	}

	return Site{}, false
}

func (j *documentJudge) attachElsewhere(diag *jomini.Diagnostic, site Site) {
	file := j.whole.File(site)
	occ := j.whole.Occurrence(site)
	diag.Related = []jomini.DiagnosticSite{{
		Path:         file.Path,
		RelativePath: file.RelativePath,
		Origin:       file.Origin,
		FileIndex:    site.File,
		Span:         occ.Span,
	}}
}

func (j *documentJudge) judgeDefinition(stmt int32, def *lang.Copy) {
	db := j.schema.Databases[def.Database]
	if db == nil || !def.IsOwn() {
		return
	}

	tree := j.document.Tree
	ref := lang.Reference{Database: def.Database, Name: def.Name}
	factMap := lang.DescribeReference(ref)
	misplaced := slices.ContainsFunc(j.document.Diagnostics, func(diag jomini.Diagnostic) bool {
		return diag.Code == lang.CheckMisplacedEntryMode && diag.Span.End == def.Span.Start
	})

	switch {
	case def.Mode != "" && !misplaced && j.isOrphan(ref, def.Mode):
		factMap["mode"] = def.Mode
		j.add(CheckOrphanEntryMode, def.Span, certainSource, factMap, def.Mode, def.Name)

	case def.Mode == "" && !def.Local && j.isPriorityTied(ref, def.Priority):
		factMap["key"] = db.WinnerRule.PriorityKey
		j.add(
			CheckConflictingPriority,
			def.Span,
			certainSource,
			factMap,
			def.Name,
			db.WinnerRule.PriorityKey,
		)
	}

	titleStmt, ok := lang.FindTextKey(tree, stmt, lang.TitleKey)
	if !ok {
		return
	}

	key := tree.Unquoted(tree.Statements[titleStmt].Value)
	if _, shown := j.index.FindLocalization(j.schema, key, j.languages); !shown {
		missingFacts := lang.DescribeReference(ref)
		missingFacts["key"] = key
		diag := jomini.MakeDiagnostic(CheckMissingTitleLoc, def.Span, certainSource, key, def.Name)
		diag.Facts = missingFacts
		if site, ok := j.findElsewhere([]lang.Reference{{Database: lang.LocalizationDatabase, Name: key}}); ok {
			j.attachElsewhere(&diag, site)
		}

		j.diagnostics = append(j.diagnostics, diag)
	}
}

func (j *documentJudge) isOrphan(reference lang.Reference, prefix string) bool {
	modes := j.schema.EntryModes
	if len(modes) == 0 {
		modes = lang.AllEntryModes()
	}

	mode, _ := lang.LookupEntryMode(prefix, modes)
	if mode.Optional() || mode.Creates() {
		return false
	}

	_, acts := j.findKept(j.index, reference)

	return !acts
}

func (j *documentJudge) isPriorityTied(reference lang.Reference, priority int) bool {
	if j.position < 0 || !j.index.IsLoaded(j.position) {
		return false
	}

	winner, ok := j.findKept(j.index, reference)

	return ok && winner.Cause == lang.CausePriority &&
		int(j.index.Occurrence(winner.Site).Priority) == priority
}

func (j *documentJudge) judgeEntries() {
	locFile, file := j.document.Entries, j.document.File
	if j.position >= 0 && j.index.Unmarked[j.position] {
		j.add(CheckMissingBOM, jomini.Span{}, certainSource, map[string]string{})
	}

	held := slices.Contains(j.languages, locFile.Language)
	for pos, entry := range locFile.Entries {
		refs := slices.Clone(j.document.EntryRecords[pos].References)
		refs = slices.DeleteFunc(refs, func(ref lang.Reference) bool {
			return ref.Database == lang.LocalizationDatabase &&
				(!held || j.index.isReferencedByGame(j.schema, ref.Database, ref.Name))
		})

		j.judgeMissing(refs)
		j.judgeCalls(entry.Segments, "")
	}

	locRule := j.schema.Localization
	if _, replaces := locRule.FindReplaceRank(file.StageRelativePath(), locFile.Language); replaces {
		return
	}

	counts := make(map[string]int, len(locFile.Entries))
	for _, entry := range locFile.Entries {
		counts[entry.Key]++
	}

	langLabel := loc.DescribeLanguage(locFile.Language)
	for _, entry := range locFile.Entries {
		count := counts[entry.Key]
		for _, site := range j.index.ListLocalizations(entry.Key) {
			if site.File == j.position || j.index.Language(site) != locFile.Language || !j.index.IsLoaded(site.File) {
				continue
			}

			other := j.index.File(site)
			_, replaces := locRule.FindReplaceRank(other.StageRelativePath(), locFile.Language)
			if !replaces && (other.Origin == file.Origin ||
				(other.Origin == files.OriginVanilla && locRule.LogsRepeatedKey)) {
				count++
			}
		}

		if count > 1 {
			factMap := lang.DescribeReference(lang.Reference{
				Database: lang.LocalizationDatabase,
				Name:     entry.Key,
			})
			factMap["language"] = locFile.Language
			factMap["count"] = strconv.Itoa(count)
			j.add(
				CheckDuplicateLocKey,
				entry.KeySpan,
				certainSource,
				factMap,
				entry.Key,
				strconv.Itoa(count),
				langLabel,
			)
		}
	}
}

func (j *documentJudge) judgeCalls(segments []loc.Segment, dataContext string) {
	dumpSrc := facts.Source{Kind: facts.SourceDumps, Certainty: facts.CertaintyCertain}
	for _, seg := range segments {
		dataCall := seg.DataCall
		if dataCall == nil {
			continue
		}

		stepIdx, before, ok := j.schema.FindUnlisted(*dataCall, dataContext)
		if !ok {
			continue
		}

		label := dataCall.Steps[stepIdx].Text
		isDefined := func(database string) bool {
			return len(j.index.Resolve(lang.Reference{Database: database, Name: label})) > 0
		}
		saved := stepIdx == 0 && label != "" &&
			(unicode.IsLower(rune(label[0])) || isDefined(lang.SavedScopesDatabase))
		if saved || j.schema.UnlistedCalls[before+"."+label] ||
			slices.ContainsFunc(guiStepDBNames, isDefined) {
			continue
		}

		factMap := lang.DescribeReference(lang.Reference{Name: label})
		factMap["type"] = before
		j.add(CheckUnknownDataFunction, dataCall.Steps[stepIdx].Span, dumpSrc, factMap, before, label)
	}
}
