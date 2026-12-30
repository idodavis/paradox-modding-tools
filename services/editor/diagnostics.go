package editor

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/services/workspace"
)

// Health question ids matching pmt.yaml.
const (
	QuestionConflicts = "conflicts"
	QuestionHealth    = "health"
	QuestionLog       = "log"
	QuestionPatch     = "patch"
)

// Check codes produced directly in editor diagnostics.
const (
	CheckSupportedVersion = "made-for-another-game-version"
	CheckHeaderMismatch   = "header-of-another-language"
	CheckWrongLocFolder   = "wrong-localization-folder"
	CheckPatchRemoved     = "removed-by-a-game-patch"
	CheckPatchRenamed     = "renamed-by-a-game-patch"
	CheckGameFileChanged  = "game-file-changed-under-the-copy"
	CheckGameDefChanged   = "game-definition-changed-under-the-copy"

	factName = "name"
)

var (
	certainDiagSource = facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	patchableChecks   = []string{
		lang.CheckUnknownKey,
		index.CheckUnresolved,
		index.CheckUnknownLocKey,
	}
	keyFacts = map[string]string{
		index.CheckMissingTitleLoc: "key",
		index.CheckUnknownLocKey:   factName,
		index.CheckLiteralText:     factName,
	}
)

type judgedFile struct {
	diagnostics []jomini.Diagnostic
	edits       int64
}

// Judge returns filePath's diagnostics in the open workspace, excluding checks disabled in
// settings.
func (s *Service) Judge(filePath string) ([]jomini.Diagnostic, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	diagnostics, err := s.JudgeFile(ws, filePath)

	return s.listEnabled(ws.ID, diagnostics), err
}

// JudgeText returns the diagnostics filePath would have with text, excluding disabled checks.
//
//wails:ignore
func (s *Service) JudgeText(filePath, text string) ([]jomini.Diagnostic, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	if !isJudged(place) {
		return []jomini.Diagnostic{}, nil
	}

	return s.listEnabled(ws.ID, judgeDocument(ws, place, ws.WalkText(place, text))), nil
}

// ListNewDiagnostics returns the diagnostics a reviewed file has that its baseline did not have.
func (s *Service) ListNewDiagnostics(filePath string) ([]jomini.Diagnostic, error) {
	baseline, err := s.Workspace.Baseline(filePath)
	if err != nil {
		return nil, err
	}

	diagnostics, err := s.Judge(filePath)
	if err != nil {
		return nil, err
	}

	baselineDiagnostics, err := s.JudgeText(filePath, baseline)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(diagnostics, func(diagnostic jomini.Diagnostic) bool {
		return slices.ContainsFunc(baselineDiagnostics, func(other jomini.Diagnostic) bool {
			return other.Code == diagnostic.Code && other.Sentence == diagnostic.Sentence
		})
	}), nil
}

func (s *Service) listEnabled(workspaceID string, diagnostics []jomini.Diagnostic) []jomini.Diagnostic {
	disabled := s.Workspace.Config.ListSetting(workspaceID, "code.checks")

	return slices.DeleteFunc(diagnostics, func(diagnostic jomini.Diagnostic) bool {
		return slices.Contains(disabled, diagnostic.Code)
	})
}

// JudgeFiles judges paths in parallel against ws, returning empty slices for unreadable files.
//
//wails:ignore
func (s *Service) JudgeFiles(ws *workspace.Workspace, paths []string) [][]jomini.Diagnostic {
	diagnostics := make([][]jomini.Diagnostic, len(paths))

	var group errgroup.Group
	group.SetLimit(files.Workers)
	for position, filePath := range paths {
		group.Go(func() error {
			diagnostics[position], _ = s.JudgeFile(ws, filePath)

			return nil
		})
	}

	_ = group.Wait()

	return diagnostics
}

// JudgeFile judges filePath against ws, caching the result until a scan, load-order update or
// buffer edit invalidates it.
//
//wails:ignore
func (s *Service) JudgeFile(ws *workspace.Workspace, filePath string) ([]jomini.Diagnostic, error) {
	place := ws.Locate(filePath)
	if !isJudged(place) {
		return []jomini.Diagnostic{}, nil
	}

	edits := int64(-1)
	if _, open := ws.LookupBuffer(filePath); open {
		edits = ws.Edits()
	}

	stamp := orderStamp(ws)

	s.mu.Lock()
	last, ok := s.judged[place.FoldedPath]
	ok = ok && s.index == ws.Index && s.stamp == stamp && last.edits == edits
	s.mu.Unlock()
	if ok {
		return slices.Clone(last.diagnostics), nil
	}

	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, err
	}

	diagnostics := judgeDocument(ws, place, document)

	s.mu.Lock()
	if s.index != ws.Index || s.stamp != stamp {
		s.index, s.stamp, s.judged = ws.Index, stamp, map[string]judgedFile{}
	}

	s.judged[place.FoldedPath] = judgedFile{diagnostics: diagnostics, edits: edits}
	s.mu.Unlock()

	return slices.Clone(diagnostics), nil
}

func orderStamp(ws *workspace.Workspace) int64 {
	var sum int64
	for position, mod := range ws.Order {
		sum = sum*31 + int64(position+1) + int64(len(mod.ID)+len(mod.Start))
		if mod.Judged {
			sum += 7
		}
	}

	return sum ^ ws.Index.Stamp
}

func isJudged(place workspace.Place) bool {
	if place.Format == files.FormatGUI && place.Database == "" {
		return false
	}

	rel := strings.ToLower(place.RelativePath)

	return place.Format == files.FormatLocalization ||
		place.Format.IsScript() ||
		place.Format == files.FormatDescriptor ||
		(place.Format == files.FormatText &&
			place.Origin != files.OriginVanilla &&
			strings.HasSuffix(rel, ".yml"))
}

func judgeDocument(
	ws *workspace.Workspace,
	place workspace.Place,
	document lang.Document,
) []jomini.Diagnostic {
	tree := document.Tree

	var diagnostics []jomini.Diagnostic
	switch {
	case place.Format == files.FormatDescriptor:
		return finalizeDiagnostics(ws, place, tree, judgeDescriptor(ws, place, tree))

	case place.Format == files.FormatLocalization:
		diagnostics = slices.Clone(document.Entries.Diagnostics)

	case !place.Format.IsScript():
		return finalizeDiagnostics(ws, place, tree, judgeFolders(place))

	default:
		diagnostics = slices.Clone(tree.Diagnostics)
	}

	if place.Origin == files.OriginVanilla {
		return finalizeDiagnostics(ws, place, tree, diagnostics)
	}

	if document.Entries != nil {
		diagnostics = append(diagnostics, judgeHeader(document.Entries, place)...)
		diagnostics = append(diagnostics, judgeFolders(place)...)
		for _, entry := range document.Entries.Entries {
			diagnostics = append(diagnostics, loc.ListMarkupDiagnostics(entry.Segments)...)
		}
	}

	patches := ws.ListModPatches(place.Origin)
	if stale := judgeCopy(ws, place); len(stale) > 0 {
		diagnostics = append(diagnostics, stale...)
	} else {
		diagnostics = append(diagnostics, judgeDefinitions(ws, patches, document)...)
	}

	narrowed := ws.Index
	if place.Origin != "" {
		narrowed = ws.Index.Narrow(append([]string{place.Origin}, ws.ListDependencies(place.Origin)...))
	}

	for _, diag := range narrowed.Judge(ws.Schema, ws.Index, document, ws.Languages(), ws.LoadTree) {
		if len(diag.Related) == 0 {
			diag = applyPatches(patches, diag)
		}

		diagnostics = append(diagnostics, diag)
	}

	return finalizeDiagnostics(ws, place, tree, diagnostics)
}

func judgeDescriptor(
	ws *workspace.Workspace,
	place workspace.Place,
	tree *jomini.Tree,
) []jomini.Diagnostic {
	descriptor, err := workspace.ParseDescriptor(place.Path, tree.Src)
	version := ws.Schema.Version
	matches, known := patch.MatchVersion(descriptor.SupportedVersion, version)
	if err != nil || matches || !known {
		return []jomini.Diagnostic{}
	}

	span := jomini.Span{}
	if key := strings.Index(tree.Src, "supported"); key >= 0 {
		if value := strings.Index(tree.Src[key:], descriptor.SupportedVersion); value >= 0 {
			span = jomini.Span{
				Start: key + value,
				End:   key + value + len(descriptor.SupportedVersion),
			}
		}
	}

	modName := cmp.Or(descriptor.Name, "This mod")
	diag := jomini.MakeDiagnostic(
		CheckSupportedVersion,
		span,
		certainDiagSource,
		modName,
		descriptor.SupportedVersion,
		version,
	)
	diag.Facts = map[string]string{
		factName:    modName,
		"database":  lang.DescribeDefinition("", false),
		"mod":       modName,
		"supported": descriptor.SupportedVersion,
		"version":   version,
	}

	return []jomini.Diagnostic{diag}
}

func applyPatches(patches patch.Patches, diag jomini.Diagnostic) jomini.Diagnostic {
	if !slices.Contains(patchableChecks, diag.Code) {
		return diag
	}

	name := diag.Facts[factName]
	if replacement, version, ok := patches.FindRename(name); ok {
		next := jomini.MakeDiagnostic(
			CheckPatchRenamed,
			diag.Span,
			certainDiagSource,
			name,
			replacement,
			version,
		)
		next.Facts = cloneFacts(diag.Facts)
		next.Facts["version"] = version
		next.Facts["replacement"] = replacement

		return next
	}

	if version, ok := patches.FindRemoval(name, diag.Code != lang.CheckUnknownKey); ok {
		next := jomini.MakeDiagnostic(
			CheckPatchRemoved,
			diag.Span,
			certainDiagSource,
			name,
			version,
		)
		next.Facts = cloneFacts(diag.Facts)
		next.Facts["version"] = version

		return next
	}

	return diag
}

func judgeCopy(ws *workspace.Workspace, place workspace.Place) []jomini.Diagnostic {
	change, version, ok := ws.FindGameChange(place)
	if !ok {
		return nil
	}

	diag := jomini.MakeDiagnostic(
		CheckGameFileChanged,
		jomini.Span{},
		certainDiagSource,
		string(change.Status),
		version,
	)
	diag.Facts = map[string]string{
		factName:   change.RelativePath,
		"database": lang.DescribeDefinition(lang.FilesDatabase, false),
		"status":   string(change.Status),
		"version":  version,
	}

	return []jomini.Diagnostic{diag}
}

func judgeDefinitions(
	ws *workspace.Workspace,
	patches patch.Patches,
	document lang.Document,
) []jomini.Diagnostic {
	var diagnostics []jomini.Diagnostic
	for _, record := range document.Records {
		definition := record.Definition
		if !record.Defines || definition.Local || !definition.IsOwn() {
			continue
		}

		database := ws.Schema.Databases[definition.Database]
		if database == nil || database.WinnerRule.KeepsEvery() {
			continue
		}

		key := ws.Index.ToCaseless(definition.Database, definition.Name)
		version, ok := patches.FindChange(definition.Database, key)
		if !ok {
			continue
		}

		diag := jomini.MakeDiagnostic(
			CheckGameDefChanged,
			definition.Span,
			certainDiagSource,
			definition.Name,
			"changed",
			version,
		)
		diag.Facts = lang.DescribeReference(lang.Reference{
			Database: definition.Database,
			Name:     definition.Name,
		})
		diag.Facts["status"] = "changed"
		diag.Facts["version"] = version
		diagnostics = append(diagnostics, diag)
	}

	return diagnostics
}

func judgeHeader(file *loc.File, place workspace.Place) []jomini.Diagnostic {
	suffix := loc.FindSuffixLanguage(place.Path)
	if suffix == "" || file.Language == "" || strings.EqualFold(suffix, file.Language) {
		return nil
	}

	diag := jomini.MakeDiagnostic(
		CheckHeaderMismatch,
		jomini.Span{},
		certainDiagSource,
		loc.DescribeLanguage(suffix),
		loc.DescribeLanguage(file.Language),
	)
	diag.Facts = map[string]string{"language": suffix, "header": file.Language}

	return []jomini.Diagnostic{diag}
}

func judgeFolders(place workspace.Place) []jomini.Diagnostic {
	diagnostics := []jomini.Diagnostic{}
	folders := strings.Split(strings.ToLower(place.RelativePath), "/")
	for _, folder := range folders[:len(folders)-1] {
		if right, ok := loc.MisspelledFolders[folder]; ok {
			diag := jomini.MakeDiagnostic(
				CheckWrongLocFolder,
				jomini.Span{},
				certainDiagSource,
				right,
				folder,
			)
			diag.Facts = map[string]string{"wrong": folder, "right": right}
			diagnostics = append(diagnostics, diag)
		}
	}

	return diagnostics
}

func finalizeDiagnostics(
	ws *workspace.Workspace,
	place workspace.Place,
	tree *jomini.Tree,
	diagnostics []jomini.Diagnostic,
) []jomini.Diagnostic {
	for position := range diagnostics {
		diag := &diagnostics[position]
		check, _ := facts.LookupCheck(diag.Code)
		diag.Label = check.Title
		diag.Topic = check.Topic
		diag.Severity = cmp.Or(diag.Severity, facts.CapSeverity(check.Severity, diag.Source))
		diag.Range = jomini.ToRange(tree.Src, tree.Lines, diag.Span)
		if diag.Facts == nil {
			diag.Facts = map[string]string{}
		}

		if diag.Source.Kind == 0 {
			if len(diag.Args) > 0 {
				diag.Facts["why"] = diag.Args[0]
			}

			diag.Sentence = facts.FormatSentence(check.Sentence, diag.Args...)
		}

		if len(diag.Related) > 0 {
			attachRelatedRange(ws, place, check, diag)
		}
	}

	return diagnostics
}

func attachRelatedRange(
	ws *workspace.Workspace,
	place workspace.Place,
	check facts.Check,
	diag *jomini.Diagnostic,
) {
	related := &diag.Related[0]
	if source, err := ws.LoadSource(related.Path); err == nil && related.Span.End <= len(source) {
		related.Range = jomini.ToRange(source, jomini.NewLines(source), related.Span)
	}

	otherMod := ws.DescribeMod(related.Origin)
	keyOrName := cmp.Or(diag.Facts["key"], diag.Facts[factName])
	diag.Facts["mod"] = ws.DescribeMod(place.Origin)
	diag.Facts["other"] = otherMod
	diag.Facts["file"] = related.RelativePath
	if check.ElsewhereSentence != "" {
		diag.Args = []string{otherMod, keyOrName}
		diag.Sentence = facts.FormatSentence(check.ElsewhereSentence, diag.Args...)
	}
}

func cloneFacts(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}

	return cloned
}

// DiagnosticSegments formats a diagnostic's check sentence into styled segments.
func DiagnosticSegments(diag jomini.Diagnostic) []facts.SentenceSegment {
	check, ok := facts.LookupCheck(diag.Code)
	if !ok {
		return []facts.SentenceSegment{{Text: diag.Sentence}}
	}

	template := check.Sentence
	if len(diag.Related) > 0 && check.ElsewhereSentence != "" {
		template = check.ElsewhereSentence
	}

	if len(diag.Args) == 0 && facts.CountPlaceholders(template) > 0 {
		return []facts.SentenceSegment{{Text: diag.Sentence}}
	}

	return facts.FormatSegments(template, diag.Args...)
}

// JoinSegments concatenates styled sentence segments into one plain string.
func JoinSegments(segments []facts.SentenceSegment) string {
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}

	return text.String()
}

// DescribeCount formats an integer with thousands commas, such as 1,350.
func DescribeCount(count int) string {
	text := strconv.Itoa(count)
	for start := len(text) - 3; start > 0 && text[start-1] != '-'; start -= 3 {
		text = text[:start] + "," + text[start:]
	}

	return text
}

// Plural formats count with its singular or plural noun, such as 1 file or 1,350 files.
func Plural(count int, noun, nouns string) string {
	if count == 1 {
		return DescribeCount(count) + " " + noun
	}

	return DescribeCount(count) + " " + nouns
}
