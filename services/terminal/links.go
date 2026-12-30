package terminal

import (
	"path/filepath"
	"regexp"
	"strconv"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

var outputSiteRegexp = regexp.MustCompile(
	`([A-Za-z]:[\\/](?:[^\\/:*?"<>|\r\n]+[\\/])*[^\\/:*?"<>|\s]+\.\w+|[\\/]?(?:[^\s"'<>|:*?()\[\],]+[\\/])*` +
		`[^\s\\/"'<>|:*?()\[\],]+\.\w+)` +
		`(?::(\d+)(?:[:.](\d+))?|#(\d+)(?::(\d+))?|\((\d+)(?:,\s?(\d+))?\)|\[(\d+)(?:,\s?(\d+))?\]|` +
		`"?,? line (\d+)(?:,? col(?:umn)? (\d+))?)`,
)

// An OutputSite is a file path and line number detected in one line of a shell's output.
type OutputSite struct {
	Start int         `json:"start"`
	End   int         `json:"end"`
	Site  editor.Site `json:"site"`
}

// FindOutputSites returns up to ten workspace file sites detected in one line of output from shell
// id, or nil for an unknown shell or a line over 2,000 bytes.
func (s *Service) FindOutputSites(id, text string) []OutputSite {
	const (
		maxLineBytes = 2000
		maxSites     = 10
	)

	running, err := s.findRunning(id)
	if err != nil || len(text) > maxLineBytes {
		return nil
	}

	var sites []OutputSite
	for _, match := range outputSiteRegexp.FindAllStringSubmatchIndex(text, maxSites) {
		place, ok := s.resolveOutputPlace(running.info.Folder, text[match[2]:match[3]])
		if !ok {
			continue
		}

		site := OutputSite{
			Start: jomini.CountUnits(text[:match[0]]),
			End:   jomini.CountUnits(text[:match[1]]),
			Site:  editor.Site{Place: place},
		}

		for group := 4; group < len(match); group += 4 {
			if match[group] >= 0 {
				site.Site.Line, _ = strconv.Atoi(text[match[group]:match[group+1]])
				if match[group+2] >= 0 {
					column, _ := strconv.Atoi(text[match[group+2]:match[group+3]])
					site.Site.Range = jomini.Range{
						StartLine:   site.Site.Line,
						StartColumn: column,
						EndLine:     site.Site.Line,
						EndColumn:   column,
					}
				}

				break
			}
		}

		sites = append(sites, site)
	}

	return sites
}

// ResolveReference formats filePath as an "@path " token relative to shell id's working folder.
func (s *Service) ResolveReference(id, filePath string) (string, error) {
	running, err := s.findRunning(id)
	if err != nil {
		return "", err
	}

	if rel, err := filepath.Rel(running.info.Folder, filePath); err == nil && filepath.IsLocal(rel) {
		return "@" + filepath.ToSlash(rel) + " ", nil
	}

	return "@" + filePath + " ", nil
}

func (s *Service) resolveOutputPlace(shellFolder, rawPath string) (workspace.Place, bool) {
	fullPath := rawPath
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(shellFolder, rawPath)
	}

	if files.IsFile(fullPath) {
		place := s.Workspace.Locate(fullPath)

		return place, place.Root != ""
	}

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return workspace.Place{}, false
	}

	loaded, _, ok := ws.Index.FindLoaded(filepath.ToSlash(filepath.Clean(rawPath)))
	if !ok {
		return workspace.Place{}, false
	}

	return ws.Locate(loaded.Path), true
}
