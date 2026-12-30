// Package health is the service of the Health page.
//
// It gives the frontend the diagnostic report of the open workspace's mods for a load order
// ([Service.BuildReport]), a summary of each mod's definitions, files and localizations
// ([Service.ListOverview]), side-by-side statement comparisons and code snippets for diagnostic
// sites ([Service.CompareStatements], [Service.ListSnippets]), localization key readers and missing
// language scaffolds ([Service.ListReaders], [Service.WriteScaffold]), ignored conflict pairs
// ([Service.AddIgnoredPair], [Service.RemoveIgnoredPair]), the tables of checks, severities and
// topics ([Service.ListChecks], [Service.ListSeverities], [Service.ListTopics]), and the game's
// error log ([Service.ListErrorLog]). While a workspace is open it watches the game's error log and
// sends [EventErrorLogChanged] once a burst of writes ends.
//
// Previewing another load order in [Service.BuildReport] mutates no files and saves no config;
// only [Service.WriteScaffold], [Service.AddIgnoredPair] and [Service.RemoveIgnoredPair] write to
// disk. If the error log cannot be watched, watching stops quietly without failing the workspace.
package health

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

// EventErrorLogChanged is sent when the game's error log grows while a workspace is open. It
// carries no data.
const EventErrorLogChanged = "health:error-log-changed"

func init() {
	application.RegisterEvent[application.Void](EventErrorLogChanged)
}

// Service builds mod diagnostic reports, follows the game's error log and writes localization
// scaffolds for the open workspace.
type Service struct {
	Workspace *workspace.Service
	Editor    *editor.Service

	mu      sync.Mutex
	stop    func()
	reports map[string]*reportBuild
}

// RemovedReference is one key left out by a replaced file that loaded files still refer to.
type RemovedReference struct {
	Key   string      `json:"key"`
	Count int         `json:"count"`
	First editor.Site `json:"first"`
}

// Diagnostic is one health diagnostic or error log row in a report.
type Diagnostic struct {
	Code     string         `json:"code"`
	Label    string         `json:"label"`
	Topic    string         `json:"topic"`
	Question string         `json:"question"`
	Severity facts.Severity `json:"severity"`

	Sentence []facts.SentenceSegment `json:"sentence"`
	Brief    []facts.SentenceSegment `json:"brief,omitempty"`

	// Detail is the diagnostic's primary place, such as a.txt:12, or what an error log row names.
	Detail string `json:"detail"`

	// Why explains why the winning copy wins, or why an error log row belongs to a mod.
	Why []facts.SentenceSegment `json:"why,omitempty"`

	Key string `json:"key"`

	// Database is the singular phrase for the definition's database.
	Database string `json:"database"`

	// Origin is the mod the diagnostic belongs to, or "" for the game's own error log rows.
	Origin string `json:"origin"`

	// Mods lists the mods the diagnostic concerns, in load order.
	Mods []string `json:"mods"`

	Facts map[string]string `json:"facts"`
	Sites []editor.Site     `json:"sites"`

	// Removed lists keys that replaced sites define and the kept file leaves out.
	Removed []string `json:"removed,omitempty"`

	// References lists removed keys still referred to by loaded files, most referenced first.
	References []RemovedReference `json:"references,omitempty"`

	// Defined lists where non-dependency mods in the workspace define an unresolved key.
	Defined []editor.Site `json:"defined,omitempty"`

	// Judged is true for diagnostics produced by the editor service.
	Judged bool `json:"judged"`

	// Comparable is true when the winning statement and beaten copies can be compared side by side.
	Comparable bool `json:"comparable"`

	// Order is a load order that resolves a load-order conflict.
	Order []string `json:"order,omitempty"`

	// Count is how many diagnostics or log lines this row stands for after folding repeats.
	Count int `json:"count"`

	// Repeats holds the sites of repeated diagnostics folded into this row.
	Repeats []editor.Site `json:"repeats,omitempty"`

	// Pairs lists each pair of workspace mods set against each other, in load order.
	Pairs [][2]string `json:"pairs"`
}

// WinnerChange is one key or file whose winning copy moves to another origin in a previewed load
// order.
type WinnerChange struct {
	Database string `json:"database"`
	Key      string `json:"key"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// Tally counts diagnostics of each severity.
type Tally struct {
	Counts  map[facts.Severity]int    `json:"counts"`
	Phrases map[facts.Severity]string `json:"phrases"`

	// Worst is the highest severity with at least one diagnostic, or "" when there are none.
	Worst facts.Severity `json:"worst"`
}

// CheckCount pairs one check code at one severity with its total diagnostic count in a group.
type CheckCount struct {
	Code     string         `json:"code"`
	Label    string         `json:"label"`
	Severity facts.Severity `json:"severity"`
	Count    int            `json:"count"`
}

// ReportGroup holds the folded, counted and sorted diagnostics of one question or one mod.
type ReportGroup struct {
	Tally

	// Mod is the mod's id, or "" for workspace-wide groups.
	Mod string `json:"mod"`

	Diagnostics []Diagnostic `json:"diagnostics"`

	// Languages holds the mod's language-coverage diagnostics for non-base languages.
	Languages []Diagnostic `json:"languages"`

	Checks []CheckCount `json:"checks"`
}

// Report holds the diagnostics for one load order, grouped and tallied, with any winner changes
// from the saved order.
type Report struct {
	Tally

	Conflicts ReportGroup    `json:"conflicts"`
	Patch     ReportGroup    `json:"patch"`
	Mods      []ReportGroup  `json:"mods"`
	Own       Tally          `json:"own"`
	OwnPatch  Tally          `json:"ownPatch"`
	CheckedAt time.Time      `json:"checkedAt"`
	Changes   []WinnerChange `json:"changes"`
}

// ErrorLog holds the folded rows read from the game's error log for its last run.
type ErrorLog struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	Path        string       `json:"path"`
	WrittenAt   time.Time    `json:"writtenAt"`

	// Unloaded lists workspace mods the game's last run did not mount.
	Unloaded []string `json:"unloaded"`

	// Copies maps a workspace mod id to another folder of the same mod mounted in its place.
	Copies map[string]string `json:"copies"`
}

// Overview summarizes what one mod defines and which dependencies its own files are judged with.
type Overview struct {
	Mod           string         `json:"mod"`
	Counts        map[string]int `json:"counts"`
	Files         int            `json:"files"`
	Localizations int            `json:"localizations"`
	Judged        []string       `json:"judged"`
}

// Compared holds the texts of two statements for side-by-side comparison.
type Compared struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

// Snippet holds the lines of source text around one diagnostic site.
type Snippet struct {
	Text string `json:"text"`

	// Line and Last are 1-based start and end line numbers of the site within the file.
	Line int `json:"line"`
	Last int `json:"last"`
}

// ServiceStartup starts and stops watching the game's error log as workspaces open and close.
func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	events := application.Get().Event
	events.On(workspace.EventOpened, func(*application.CustomEvent) {
		ws, err := s.Workspace.OpenWorkspace()
		if err != nil {
			s.setStop(nil)

			return
		}

		s.setStop(watchErrorLog(ws, func() { events.Emit(EventErrorLogChanged) }))
	})
	events.On(workspace.EventClosed, func(*application.CustomEvent) {
		s.setStop(nil)
		s.mu.Lock()
		defer s.mu.Unlock()

		clear(s.reports)
	})

	return nil
}

// ServiceShutdown stops watching the game's error log.
func (s *Service) ServiceShutdown() error {
	s.setStop(nil)

	return nil
}

func (s *Service) setStop(stop func()) {
	s.mu.Lock()
	running := s.stop
	s.stop = stop
	s.mu.Unlock()

	if running != nil {
		running()
	}
}

// ListChecks returns every check row from pmt.yaml.
func (s *Service) ListChecks() []facts.Check {
	return facts.ListChecks()
}

// ListSeverities returns the diagnostic severities from pmt.yaml, worst first.
func (s *Service) ListSeverities() []facts.SeverityRow {
	return facts.ListSeverities()
}

// ListTopics returns the check topics from pmt.yaml in display order.
func (s *Service) ListTopics() []facts.Topic {
	return facts.ListTopics()
}

// ListOverview counts each mod's definitions, files and unique localization keys, along with the
// dependency mods it is judged against.
func (s *Service) ListOverview() ([]Overview, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	modIndex := ws.Index
	overviews := make([]Overview, len(ws.Order))
	positions := make(map[string]int, len(ws.Order))
	for position, mod := range ws.Order {
		overviews[position] = Overview{
			Mod:    mod.ID,
			Counts: make(map[string]int),
			Judged: slices.Clone(ws.ListDependencies(mod.ID)),
		}
		positions[mod.ID] = position
	}

	for _, file := range modIndex.ListOwnFiles() {
		position, ok := positions[modIndex.Files[file].Origin]
		if !ok {
			continue
		}

		overviews[position].Files++
		for database, count := range modIndex.CountDefinitions(file) {
			overviews[position].Counts[lang.DescribeDefinition(database, true)] += count
		}
	}

	// Each localization key counts once per mod regardless of how many languages translate it.
	_, localizations := listOwnSites(modIndex)
	keys := listUnique(localizations, func(site index.Site) [2]string {
		return [2]string{modIndex.File(site).Origin, modIndex.ToReference(site).Name}
	})
	for _, key := range keys {
		if position, ok := positions[key[0]]; ok {
			overviews[position].Localizations++
		}
	}

	return overviews, nil
}

// CompareStatements returns the texts of the statements starting on left's and right's lines.
func (s *Service) CompareStatements(left, right editor.Site) (Compared, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Compared{}, err
	}

	first, err := findStatementText(ws, left)
	if err != nil {
		return Compared{}, err
	}

	second, err := findStatementText(ws, right)
	if err != nil {
		return Compared{}, err
	}

	return Compared{Left: first, Right: second}, nil
}

func findStatementText(ws *workspace.Workspace, site editor.Site) (string, error) {
	tree, err := ws.LoadTree(site.Place.Path)
	if err != nil {
		return "", err
	}

	statement, ok := findLineStatement(tree, site.Line)
	if !ok {
		return "", fmt.Errorf("no statement starts at line %d of %s", site.Line, site.Place.Path)
	}

	return tree.Text(tree.Statements[statement].Span), nil
}

func findLineStatement(tree *jomini.Tree, line int) (int32, bool) {
	span := tree.Lines.LineSpan(min(max(line-1, 0), tree.Lines.CountLines()-1))
	text := tree.Src[span.Start:span.End]

	return tree.LookupStatement(span.Start + len(text) - len(strings.TrimLeft(text, " \t")))
}

// ListSnippets returns the source snippet around each site.
func (s *Service) ListSnippets(sites []editor.Site) ([]Snippet, error) {
	const (
		maxLines    = 10
		marginLines = 2
	)

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	snippets := make([]Snippet, len(sites))
	for position, site := range sites {
		tree, err := ws.LoadTree(site.Place.Path)
		if err != nil {
			return nil, err
		}

		last := tree.Lines.CountLines() - 1
		first := min(max(site.Line-1, 0), last)
		end := min(max(site.Range.EndLine-1, first), last, first+maxLines-1)
		if statement, ok := findLineStatement(tree, site.Line); site.Range.EndLine == 0 && ok {
			stmtEnd := tree.Lines.ToPosition(tree.Statements[statement].Span.End).Line
			end = min(stmtEnd, first+maxLines-1)
		}

		margin := 0
		if end == first {
			margin = marginLines
		}

		top, bottom := max(first-margin, 0), min(end+margin, last)
		snippets[position] = Snippet{
			Text: tree.Src[tree.Lines.LineSpan(top).Start:tree.Lines.LineSpan(bottom).End],
			Line: top + 1,
			Last: end + 1,
		}
	}

	return snippets, nil
}

// ListReaders returns every reference in script, GUI and localization to the localization key.
func (s *Service) ListReaders(key string) ([]editor.Site, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	references := ws.Index.ListReferencesTo(ws.Schema, lang.LocalizationDatabase, key)
	sites := make([]editor.Site, len(references))
	for position, refSite := range references {
		sites[position] = editor.ToSite(ws, ws.Index, refSite)
	}

	return sites, nil
}

// WriteScaffold appends any base-language localization entries that modID lacks in language, using
// the English text as a placeholder, and returns the paths written.
func (s *Service) WriteScaffold(modID, language string) ([]string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	mod, ok := s.Workspace.LookupMod(modID)
	if !ok || mod.Broken {
		return nil, fmt.Errorf("the mod %s is not in the workspace or has no folder", modID)
	}

	if language == "" || language != files.ToSlug(language) {
		return nil, fmt.Errorf("%q is not a language", language)
	}

	scaffolds := ListScaffolds(ws.Index, mod, language)
	paths := slices.Sorted(maps.Keys(scaffolds))
	changes := make([]workspace.FileChange, len(paths))
	for position, target := range paths {
		text, err := files.ReadOptionalText(target)
		if err == nil && strings.TrimSpace(text.Text) == "" {
			if err = s.Workspace.CreateLocalization(target); err == nil {
				text, err = files.ReadOptionalText(target)
			}
		}

		if err == nil {
			text.Text += loc.EncodeAddition(text.Text, scaffolds[target])
			err = s.Workspace.Write(target, text)
		}

		if err != nil {
			return paths[:position], err
		}

		changes[position] = workspace.FileChange{Path: target}
	}

	// Unreadable files wait for the folder watcher's next rescan.
	_ = ws.Rescan(changes)

	return paths, nil
}

// ListScaffolds returns mod's base-language localization entries that lack an entry in language,
// grouped by the target file path in that language.
func ListScaffolds(
	modIndex *index.Index, mod workspace.Mod, language string,
) map[string][]loc.Entry {
	_, localizations := listOwnSites(modIndex)
	scaffolds := make(map[string][]loc.Entry)
	byLanguage := groupLocalizations(modIndex, localizations)[mod.ID]
	for _, site := range listUntranslated(modIndex, byLanguage, language) {
		rel := loc.ToLanguageRelativePath(modIndex.File(site).RelativePath, language)
		target := files.Join(mod.Folder, rel)
		scaffolds[target] = append(scaffolds[target], loc.Entry{
			Key:  modIndex.ToReference(site).Name,
			Text: modIndex.Text(site),
		})
	}

	return scaffolds
}

func groupLocalizations(
	modIndex *index.Index, localizations []index.Site,
) map[string]map[string][]index.Site {
	groups := make(map[string]map[string][]index.Site)
	for _, site := range localizations {
		origin, language := modIndex.File(site).Origin, modIndex.Language(site)
		if groups[origin] == nil {
			groups[origin] = make(map[string][]index.Site)
		}

		groups[origin][language] = append(groups[origin][language], site)
	}

	return groups
}

func listUntranslated(
	modIndex *index.Index, byLanguage map[string][]index.Site, language string,
) []index.Site {
	listed := make(map[string]bool)
	for _, site := range byLanguage[language] {
		listed[modIndex.ToReference(site).Name] = true
	}

	var untranslated []index.Site
	for _, site := range byLanguage[loc.BaseLanguage] {
		if key := modIndex.ToReference(site).Name; !listed[key] {
			listed[key] = true
			untranslated = append(untranslated, site)
		}
	}

	return untranslated
}
