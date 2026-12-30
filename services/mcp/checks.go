package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/almanac"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

type queryKey struct {
	Page   string
	Key    string
	Help   string
	Values []string
	Verify func(*Service, string) error
}

const nodeHint = "find_subjects gives node ids, such as events:my_mod.0001 or goods:books"

var queryKeys = []queryKey{
	{
		Page:   "almanac",
		Key:    "subject",
		Help:   "a node's id from find_subjects, such as events:my_mod.0001 or goods:books",
		Verify: (*Service).verifyNode,
	},
	{
		Page:   "almanac",
		Key:    "node",
		Help:   "a node's id, selected with its detail shown",
		Verify: (*Service).verifyNode,
	},
	{
		Page: "almanac",
		Key:  "conditions",
		Help: "the view's filter as JSON, as build_canvas takes it, its parts left out at the " +
			"defaults",
		Verify: (*Service).verifyFilter,
	},
	{
		Page: "almanac",
		Key:  "picked",
		Help: "the ids of production methods, joined by commas: each one's group of a building " +
			"runs it",
		Verify: (*Service).verifyPicked,
	},
	{
		Page:   "almanac",
		Key:    "direction",
		Help:   "a tree read left to right instead of top to bottom",
		Values: []string{"right"},
	},
	{
		Page:   "health",
		Key:    "view",
		Help:   "the view shown; left out, the first with a row for code or name",
		Values: []string{"summary", "conflicts", "patch", "mod", "log"},
	},
	{
		Page:   "health",
		Key:    "mod",
		Help:   "the mod the mod view shows, by its id",
		Verify: (*Service).verifyMod,
	},
	{
		Page:   "health",
		Key:    "code",
		Help:   "a check's code from list_checks, whose rows are shown",
		Verify: (*Service).verifyCheckCode,
	},
	{
		Page: "health",
		Key:  "name",
		Help: "a key, whose rows are shown",
	},
	{
		Page:   "patch-center",
		Key:    "patch",
		Help:   "the version shown, left out for Your mods",
		Verify: (*Service).verifyPatch,
	},
	{
		Page: "patch-center",
		Key:  "find",
		Help: "a text found in the version's notes",
	},
	{
		Page:   "publish",
		Key:    "mod",
		Help:   "the mod shown, by its id",
		Verify: (*Service).verifyMod,
	},
	{
		Page:   "publish",
		Key:    "compare",
		Help:   "the comparison of the mod with its Steam Workshop item",
		Values: []string{"steam"},
	},
}

func (s *Service) verifyPage(page string, query map[string]string) error {
	if page == "" {
		if len(query) > 0 {
			return errors.New("a query needs a page")
		}

		return nil
	}

	s.mu.Lock()
	ids := make([]string, 0, len(s.pages))
	for _, known := range s.pages {
		ids = append(ids, known.ID)
	}
	s.mu.Unlock()

	if len(ids) > 0 && !slices.Contains(ids, page) {
		return fmt.Errorf("PMT has no page %q; its pages are %s", page, strings.Join(ids, ", "))
	}

	var keys []string
	for _, row := range queryKeys {
		if row.Page == page {
			keys = append(keys, row.Key)
		}
	}

	var errs []error
	for _, key := range slices.Sorted(maps.Keys(query)) {
		pos := slices.IndexFunc(queryKeys, func(row queryKey) bool {
			return row.Page == page && row.Key == key
		})
		var row queryKey
		if pos >= 0 {
			row = queryKeys[pos]
		}

		value := query[key]
		switch {
		case pos < 0 && len(keys) == 0:
			errs = append(errs, fmt.Errorf("%s takes no query", page))

		case pos < 0:
			errs = append(errs, fmt.Errorf(
				"%s takes no %q in its query; it takes %s", page, key, lang.JoinList(keys, "or"),
			))

		case len(row.Values) > 0 && !slices.Contains(row.Values, value):
			errs = append(errs, fmt.Errorf(
				"%s's %s is %s, not %q", page, key, lang.JoinList(row.Values, "or"), value,
			))

		case row.Verify != nil:
			errs = append(errs, row.Verify(s, value))
		}
	}

	return errors.Join(errs...)
}

func (s *Service) verifyNode(id string) error {
	_, err := s.Almanac.BuildDetail(id)

	return hintNode(err)
}

func (s *Service) verifyPicked(ids string) error {
	var errs []error
	for id := range strings.SplitSeq(ids, ",") {
		errs = append(errs, s.verifyNode(id))
	}

	return errors.Join(errs...)
}

func hintNode(err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("%w; %s", err, nodeHint)
}

func (s *Service) verifyFilter(text string) error {
	if err := json.Unmarshal([]byte(text), &almanac.Filter{}); err != nil {
		return fmt.Errorf("conditions is a filter as JSON, as build_canvas takes it: %w", err)
	}

	return nil
}

func (s *Service) verifyMod(id string) error {
	if _, ok := s.Workspace.LookupMod(id); !ok {
		return fmt.Errorf(
			"the workspace has no mod %q; read_guide's workspace topic lists the mods' ids", id,
		)
	}

	return nil
}

func (s *Service) verifyCheckCode(code string) error {
	found := slices.ContainsFunc(s.Health.ListChecks(), func(row facts.Check) bool {
		return row.Code == code
	})
	if !found {
		return fmt.Errorf("no Health check has the code %q; list_checks lists them", code)
	}

	return nil
}

func (s *Service) verifyPatch(version string) error {
	listed, err := s.PatchCenter.ListPatches()
	if err != nil {
		return err
	}

	versions := make([]string, len(listed))
	for pos, row := range listed {
		versions[pos] = row.Version
	}

	if !slices.Contains(versions, version) {
		newest := strings.Join(versions[:min(len(versions), 8)], ", ")

		return fmt.Errorf("no version %q; the newest are %s", version, newest)
	}

	return nil
}

func (s *Service) verifyLanguage(language string) error {
	languages, err := s.Workspace.ListLanguages(s.Workspace.State().Install.ID)
	if err != nil {
		return err
	}

	folders := make([]string, 0, len(languages))
	for _, installed := range languages {
		folders = append(folders, installed.Folder)
	}

	if !slices.Contains(folders, language) {
		return fmt.Errorf(
			"the game has no language %q; its languages are %s",
			language, strings.Join(folders, ", "),
		)
	}

	return nil
}

func (s *Service) verifyFile(request Show) error {
	if request.Path == "" {
		hasFileParts := request.StartLine != 0 || request.EndLine != 0 ||
			request.Coat != "" || len(request.Picks) > 0
		if hasFileParts {
			return errors.New("startLine, endLine, coat and picks need a path")
		}

		return nil
	}

	place, err := s.locateFile(request.Path)
	if err != nil {
		return err
	}

	invalidLines := request.StartLine < 0 || request.EndLine < 0 ||
		(request.EndLine != 0 && request.EndLine < request.StartLine)
	if invalidLines {
		return errors.New("lines count from one, and endLine is not before startLine")
	}

	if request.Coat == "" {
		if len(request.Picks) > 0 {
			return errors.New("picks need a coat")
		}

		return nil
	}

	return s.verifyCoat(place, request.Coat)
}

func (s *Service) locateFile(path string) (workspace.Place, error) {
	place := s.Workspace.Locate(path)
	info, err := os.Stat(path)

	switch {
	case err != nil:
		return place, fmt.Errorf("PMT finds no file %s", path)

	case info.IsDir():
		return place, fmt.Errorf("%s is a folder; give a file's path", path)

	case place.Root == "":
		return place, fmt.Errorf(
			"%s is in none of the workspace's mods and the game's folders", path,
		)
	}

	return place, nil
}

func (s *Service) verifyCoat(place workspace.Place, coatKey string) error {
	coats, err := s.Visual.ListCoats(place.Path)
	if err != nil {
		return err
	}

	keys := make([]string, 0, len(coats))
	for _, row := range coats {
		keys = append(keys, row.Key)
	}

	switch {
	case len(keys) == 0:
		return fmt.Errorf("%s defines no coat of arms", place.Name)

	case !slices.Contains(keys, coatKey):
		return fmt.Errorf(
			"%s defines no coat %q; it defines %s",
			place.Name, coatKey, strings.Join(keys, ", "),
		)
	}

	return nil
}

func (s *Service) verifyLookup(lookup *Lookup) error {
	switch {
	case lookup == nil:
		return nil

	case lookup.Title != "":
		if _, err := s.Wiki.ReadPage(lookup.Title); err != nil {
			return fmt.Errorf("%w; search_pages gives the wiki's titles", err)
		}

		return nil

	case lookup.Database == "" || lookup.Key == "":
		return errors.New(
			"a lookup names a wiki page's title, or a lexicon entry's database and key",
		)
	}

	rows, err := s.Editor.BuildLexicon(lookup.Database, "", "")
	if err != nil {
		return err
	}

	found := slices.ContainsFunc(rows, func(row editor.LexiconRow) bool {
		return row.Key == lookup.Key
	})
	if !found {
		return fmt.Errorf(
			"the lexicon has no %s %q; build_lexicon lists them", lookup.Database, lookup.Key,
		)
	}

	return nil
}
