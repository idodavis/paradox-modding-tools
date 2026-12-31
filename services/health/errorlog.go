package health

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

const (
	tieFile       = "file"
	tieDefinition = "key"
	errorLogRel   = "logs/error.log"
	checkErrorLog = "error-log"
)

var (
	mountLine = regexp.MustCompile(`Mounted Data: (.+?)\s*$`)
	errorLine = regexp.MustCompile(
		`^\[(\d\d):(\d\d):(\d\d)\](?:\[([A-Z])\])?\[([A-Za-z0-9_]+\.(?:cpp|h|hpp|inl)):(\d+)\]: ?(.*)$`,
	)
	fileLine          = regexp.MustCompile(`file: *(?P<path>\S+) line: *(?P<line>\d+)`)
	quotedLine        = regexp.MustCompile(`near line: (?P<line>\d+)" in file: "(?P<path>[^"]+)"`)
	nearLine          = regexp.MustCompile(`in file: "(?P<path>[^"]+)" near line: (?P<line>\d+)`)
	pathLine          = regexp.MustCompile(`(?:^|\s)(?P<path>[^\s\[\]:'"]+\.\w+):(?P<line>\d+)\b`)
	lineColumn        = regexp.MustCompile(`line (?P<line>\d+) and column \d+ in (?P<path>\S+)`)
	identifierPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.:]*`)

	errorLocations = map[string][]*regexp.Regexp{
		game.CK3:  {fileLine, quotedLine, nearLine, pathLine},
		game.Vic3: {quotedLine, nearLine, pathLine},
		game.EU5:  {quotedLine, nearLine, pathLine, lineColumn},
	}

	rowReasons = map[string]string{
		tieFile:       "The line points at {path}, and the game loads that file from {mod}.",
		tieDefinition: "The line names {code}, and only {mod} defines it.",
	}
)

// ListErrorLog reads the game's error log into folded diagnostic rows attributed to the mods
// mounted by the game's last run.
func (s *Service) ListErrorLog() (ErrorLog, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return ErrorLog{}, err
	}

	documents := s.Workspace.Config.Folders.Documents
	errorLog := ErrorLog{Path: resolveErrorLog(documents, ws)}
	text, err := files.ReadText(errorLog.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return errorLog, nil
	}

	if err != nil {
		return ErrorLog{}, err
	}

	if stat, err := os.Stat(errorLog.Path); err == nil {
		errorLog.WrittenAt = stat.ModTime()
	}

	read := make(map[string]bool)
	for _, mod := range ws.ListLoaded() {
		read[mod.ID] = true
	}

	if folders, ok := readMountLog(documents, ws); ok {
		read, errorLog.Copies, errorLog.Unloaded = sortRunMods(ws, folders)
	}

	errorLog.Diagnostics = foldDiagnostics(
		parseLogRows(ws, text.Text),
		func(row Diagnostic) [3]string {
			var site workspace.Site
			if len(row.Sites) > 0 {
				site = row.Sites[0]
			}

			return [3]string{row.Facts["text"], site.Place.Path, strconv.Itoa(site.Line)}
		},
		func(first *Diagnostic, repeat Diagnostic) {
			first.Facts["time"] = repeat.Facts["time"]
		},
	)
	for position := range errorLog.Diagnostics {
		resolveLogOrigin(ws, read, &errorLog.Diagnostics[position])
		describeLogRow(ws, &errorLog.Diagnostics[position])
	}

	return errorLog, nil
}

func resolveErrorLog(documents string, ws *workspace.Workspace) string {
	return files.Join(ws.Game.FindUserDataFolder(documents, ws.InstallPath), errorLogRel)
}

func readMountLog(documents string, ws *workspace.Workspace) ([]string, bool) {
	userFolder := ws.Game.FindUserDataFolder(documents, ws.InstallPath)
	text, err := files.ReadText(files.Join(userFolder, game.DebugLogRelativePath))
	if err != nil {
		return nil, false
	}

	var folders []string
	for line := range strings.Lines(text.Text) {
		if match := mountLine.FindStringSubmatch(line); match != nil {
			folders = append(folders, match[1])
		}
	}

	return folders, true
}

func sortRunMods(
	ws *workspace.Workspace, folders []string,
) (read map[string]bool, copies map[string]string, unloaded []string) {
	read = make(map[string]bool)
	copies = make(map[string]string)
	others := make(map[string]string)

	for _, folder := range folders {
		position := slices.IndexFunc(ws.Order, func(mod workspace.Mod) bool {
			return files.IsWithin(mod.Folder, folder)
		})
		if position >= 0 {
			read[ws.Order[position].ID] = true

			continue
		}

		if title := readCopyTitle(ws, folder); title != "" {
			others[title] = folder
		}
	}

	for _, mod := range ws.ListLoaded() {
		if folder, ok := others[mod.Descriptor.Name]; ok && !read[mod.ID] {
			copies[mod.ID] = folder

			continue
		}

		if !read[mod.ID] {
			unloaded = append(unloaded, mod.ID)
		}
	}

	return read, copies, unloaded
}

func readCopyTitle(ws *workspace.Workspace, folder string) string {
	for _, dir := range []string{folder, filepath.Dir(folder)} {
		if descriptor, err := game.ReadDescriptor(ws.Game, dir); err == nil {
			return descriptor.Name
		}
	}

	return ""
}

func parseLogRows(ws *workspace.Workspace, text string) []Diagnostic {
	var diagnostics []Diagnostic
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if match := errorLine.FindStringSubmatch(line); match != nil {
			diagFacts := map[string]string{
				"time":     match[1] + ":" + match[2] + ":" + match[3],
				"loggedBy": match[5] + ":" + match[6],
				"text":     match[7],
			}
			diagnostics = append(diagnostics, makeDiagnostic(
				ws.Index, checkErrorLog, diagFacts, nil, match[7],
			))
		} else if len(diagnostics) > 0 && strings.TrimSpace(line) != "" {
			diagnostics[len(diagnostics)-1].Facts["text"] += "\n" + line
		}

		last := len(diagnostics) - 1
		if last >= 0 && len(diagnostics[last].Sites) == 0 {
			if site, ok := findLogSite(ws, errorLocations[ws.Game.ID], line); ok {
				diagnostics[last].Sites = []workspace.Site{site}
			}
		}
	}

	return diagnostics
}

func findLogSite(
	ws *workspace.Workspace, locations []*regexp.Regexp, line string,
) (workspace.Site, bool) {
	for _, location := range locations {
		for _, match := range location.FindAllStringSubmatch(line, -1) {
			file, _, ok := ws.Index.FindLoaded(match[location.SubexpIndex("path")])
			number, err := strconv.Atoi(match[location.SubexpIndex("line")])
			if ok && err == nil && file.Origin != game.OriginVanilla {
				return workspace.Site{
					Place: ws.Locate(file.Path),
					Line:  number,
					Range: jomini.ToLineRange(number),
				}, true
			}
		}
	}

	return workspace.Site{}, false
}

func resolveLogOrigin(
	ws *workspace.Workspace, read map[string]bool, row *Diagnostic,
) {
	if len(row.Sites) > 0 && !read[row.Sites[0].Place.Origin] {
		row.Sites = nil
	}

	switch {
	case len(row.Sites) > 0:
		row.Origin = row.Sites[0].Place.Origin
		row.Facts["why"] = tieFile
		row.Facts["named"] = row.Sites[0].Place.RelativePath

	default:
		if identifier, origin, ok := findLogOwner(ws.Schema, ws.Index, row.Facts["text"]); ok && read[origin] {
			row.Origin = origin
			row.Facts["why"] = tieDefinition
			row.Facts["named"] = identifier
		}
	}

	if row.Origin != "" {
		row.Mods = []string{row.Origin}
	}
}

func findLogOwner(
	schema *lang.Schema, modIndex *index.Index, text string,
) (identifier, origin string, ok bool) {
	for _, word := range identifierPattern.FindAllString(text, -1) {
		word = strings.TrimRight(word, ".:")
		if !strings.ContainsAny(word, "_.:0123456789") {
			continue
		}

		for _, database := range modIndex.ListDatabases(word) {
			defs := modIndex.ResolveLocal(
				schema,
				lang.Reference{Database: database, Name: word},
				-1,
			)
			origins := listOrigins(modIndex, listLoaded(modIndex, defs))
			if len(origins) == 1 && origins[0] != game.OriginVanilla {
				return word, origins[0], true
			}
		}
	}

	return "", "", false
}

func describeLogRow(ws *workspace.Workspace, row *Diagnostic) {
	describeDiagnostic(ws, row)

	var lines []string
	for line := range strings.SplitSeq(row.Facts["text"], "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}

	joined, identifier := strings.Join(lines, " · "), row.Facts["named"]
	row.Sentence = []facts.SentenceSegment{{Text: joined}}
	if start := strings.Index(joined, identifier); identifier != "" && start >= 0 {
		style := "code"
		if row.Facts["why"] == tieFile {
			style = "path"
		}

		row.Sentence = []facts.SentenceSegment{
			{Text: joined[:start]},
			{Text: identifier, Style: style},
			{Text: joined[start+len(identifier):]},
		}
	}

	if reasonTemplate := rowReasons[row.Facts["why"]]; reasonTemplate != "" {
		row.Why = facts.FormatSegments(reasonTemplate, identifier, ws.DescribeMod(row.Origin))
	}
}

// watchErrorLog calls change once the log at target was written, until the returned function is
// called.
func watchErrorLog(target string, change func()) func() {
	const debounce = 200 * time.Millisecond

	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return func() {}
	}

	// Start at the nearest existing ancestor because the game creates logs/ on first run.
	watched := ""
	follow := func() {
		nearest := files.FindNearestFolder(filepath.Dir(target))
		if nearest == watched {
			return
		}

		_ = notifier.Remove(watched)
		watched = nearest
		_ = notifier.Add(nearest)
	}
	follow()

	done := make(chan struct{})
	go func() {
		var timer *time.Timer
		defer close(done)
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()

		foldedTarget := files.FoldPath(target)
		for {
			select {
			case event, ok := <-notifier.Events:
				if !ok {
					return
				}

				if event.Has(fsnotify.Create | fsnotify.Remove | fsnotify.Rename) {
					follow()
				}

				if event.Has(fsnotify.Write|fsnotify.Create) &&
					files.FoldPath(event.Name) == foldedTarget {
					if timer != nil {
						timer.Stop()
					}

					timer = time.AfterFunc(debounce, change)
				}

			case _, ok := <-notifier.Errors:
				if !ok {
					return
				}
			}
		}
	}()

	return func() {
		_ = notifier.Close()
		<-done
	}
}
