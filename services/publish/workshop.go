package publish

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// DLC is one of the game's DLCs that a Workshop item may require.
type DLC struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IgnoreRule is one built-in file rule every Workshop upload leaves out, with its reason.
type IgnoreRule struct {
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

// Tags holds the category and version Workshop tags a listing may carry.
type Tags struct {
	Categories []string `json:"categories"`
	Versions   []string `json:"versions"`
}

const (
	dlcScript  = ".dlc"
	dlcJSON    = ".dlc.json"
	browsePage = "https://steamcommunity.com/workshop/browse/?appid=%d&l=english"
	pageScript = "valve-ssr-data"
)

var releaseNumberRegexp = regexp.MustCompile(`^\d+\.\d+`)

// ListIgnoreRules returns the built-in ignore rules for files every upload leaves out.
func (s *Service) ListIgnoreRules() []IgnoreRule {
	instructions := []string{}
	for _, file := range app.ListAgentFiles() {
		if !strings.HasPrefix(file, ".") {
			instructions = append(instructions, file)
		}
	}

	return []IgnoreRule{
		{
			Rule:   ".*",
			Reason: "Files that start with a dot belong to the author's tools, not to the game.",
		},
		{
			Rule:   gitignoreFile,
			Reason: "What the mod's own .gitignore names stays out too.",
		},
		{
			Rule:   strings.Join(instructions, "\n"),
			Reason: "Instructions for coding agents belong to the author's tools, not to the game.",
		},
	}
}

// ListDLC returns the DLCs of the open workspace's install that carry a Steam app id.
func (s *Service) ListDLC() ([]DLC, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	dlcs := []DLC{}
	for _, root := range ws.Install.Roots {
		if filepath.Base(filepath.Dir(root.Folder)) != game.DLCFolder {
			continue
		}

		dlc, err := loadDLC(ws, root.Folder)
		if err != nil {
			return nil, err
		}

		if dlc.ID != "" {
			dlcs = append(dlcs, dlc)
		}
	}

	return dlcs, nil
}

// ListTags returns the Workshop category and version tags for the open workspace's game, falling
// back to cached tags when the live Workshop page cannot be fetched.
func (s *Service) ListTags() (Tags, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Tags{}, err
	}

	cacheFolder := s.Workspace.Config.Folders.Cache
	declared, err := s.fetchTags(cacheFolder, ws.Game.SteamAppID)
	if !hasTags(declared) {
		declared = loadTags(cacheFolder, ws.Game.SteamAppID)
	}

	if !hasTags(declared) {
		return Tags{}, err
	}

	categories := toCategoryTags(declared.Versions, declared.Categories)
	slices.Sort(categories)

	return Tags{Categories: categories, Versions: declared.Versions}, nil
}

func (s *Service) listVersionTags(appID int) []string {
	cacheFolder := s.Workspace.Config.Folders.Cache
	if saved := loadTags(cacheFolder, appID); hasTags(saved) {
		return saved.Versions
	}

	shared, _, _ := s.flight.Do("tags "+strconv.Itoa(appID), func() (any, error) {
		s.mu.Lock()
		tried := s.tagFetches[appID]
		if s.tagFetches == nil {
			s.tagFetches = make(map[int]bool)
		}
		s.tagFetches[appID] = true
		s.mu.Unlock()

		if tried {
			return loadTags(cacheFolder, appID), nil
		}

		declared, _ := s.fetchTags(cacheFolder, appID)

		return declared, nil
	})
	tags, _ := shared.(Tags)

	return tags.Versions
}

func (s *Service) fetchTags(cacheFolder string, appID int) (Tags, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	body, err := s.fetchClient().Fetch(ctx, fmt.Sprintf(browsePage, appID), nil)
	if err != nil {
		return Tags{}, err
	}

	page, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Tags{}, err
	}

	script := ""
	for node := range page.Descendants() {
		if node.Type == html.ElementNode && node.FirstChild != nil &&
			slices.Contains(node.Attr, html.Attribute{Key: "id", Val: pageScript}) {
			script = node.FirstChild.Data

			break
		}
	}

	tags := Tags{Categories: []string{}, Versions: []string{}}
	for _, names := range decodeTagGroups(script) {
		if slices.ContainsFunc(names, releaseNumberRegexp.MatchString) {
			tags.Versions = append(tags.Versions, names...)
		} else {
			tags.Categories = append(tags.Categories, names...)
		}
	}

	if !hasTags(tags) {
		return Tags{}, errors.New(
			"steam's Workshop page declares no tags; its layout may have changed",
		)
	}

	return tags, app.WriteJSON(resolveTagsPath(cacheFolder, appID), tags)
}

func loadDLC(ws *workspace.Workspace, dir string) (DLC, error) {
	children, err := os.ReadDir(dir)
	if err != nil {
		return DLC{}, err
	}

	// A DLC folder with both descriptors is read from its script file first.
	for _, ending := range []string{dlcScript, dlcJSON} {
		pos := slices.IndexFunc(children, func(child os.DirEntry) bool {
			return strings.HasSuffix(child.Name(), ending)
		})
		if pos < 0 {
			continue
		}

		text, err := files.ReadText(filepath.Join(dir, children[pos].Name()))
		if err != nil {
			return DLC{}, err
		}

		var steamID, name string
		if ending == dlcScript {
			tree := jomini.Parse(text.Text)
			steamID, _ = tree.FindChildValue(0, "steam_id")
			name, _ = tree.FindChildValue(0, "name")
		} else if steamID, name, err = decodeDLCJSON(ws, text.Text); err != nil {
			return DLC{}, err
		}

		id, err := strconv.ParseUint(steamID, 10, 64)
		if err != nil || id == 0 {
			return DLC{}, nil
		}

		return DLC{ID: strconv.FormatUint(id, 10), Name: cmp.Or(name, filepath.Base(dir))}, nil
	}

	return DLC{}, nil
}

func decodeDLCJSON(ws *workspace.Workspace, text string) (steamID, name string, err error) {
	var descriptor struct {
		Name            string      `json:"name"`
		LocalizableName string      `json:"localizable_name"`
		SteamID         json.Number `json:"steam_id"`
	}
	if err := json.Unmarshal([]byte(text), &descriptor); err != nil {
		return "", "", err
	}

	name = descriptor.Name
	if localized, _, ok := ws.LookupLocalization(descriptor.LocalizableName); ok {
		name = localized
	}

	return descriptor.SteamID.String(), name, nil
}

func decodeTagGroups(script string) [][]string {
	var page struct {
		LoaderData []string `json:"loaderData"`
	}
	_ = json.Unmarshal([]byte(script), &page)

	for _, text := range page.LoaderData {
		var route struct {
			DeclaredTags struct {
				ReadyToUse []struct {
					Tags []struct {
						Name      string `json:"name"`
						AdminOnly bool   `json:"admin_only"`
					} `json:"tags"`
				} `json:"readytouse_tags"`
			} `json:"declaredTags"`
		}
		if json.Unmarshal([]byte(text), &route) != nil || route.DeclaredTags.ReadyToUse == nil {
			continue
		}

		groups := make([][]string, len(route.DeclaredTags.ReadyToUse))
		for pos, group := range route.DeclaredTags.ReadyToUse {
			for _, tag := range group.Tags {
				if !tag.AdminOnly {
					groups[pos] = append(groups[pos], tag.Name)
				}
			}
		}

		return groups
	}

	return nil
}

func hasTags(tags Tags) bool {
	return len(tags.Categories)+len(tags.Versions) > 0
}

func toCategoryTags(versions, tags []string) []string {
	categories := []string{}
	for _, tag := range tags {
		if !slices.Contains(versions, tag) && !releaseNumberRegexp.MatchString(tag) {
			categories = append(categories, tag)
		}
	}

	return categories
}

func loadTags(cacheFolder string, appID int) Tags {
	tags, _ := app.ReadJSON[Tags](resolveTagsPath(cacheFolder, appID))

	return tags
}

func resolveTagsPath(cacheFolder string, appID int) string {
	return filepath.Join(cacheFolder, "tags-"+strconv.Itoa(appID)+".json")
}

func resolveVersionTag(versions []string, supported string) string {
	release := releaseNumberRegexp.FindString(supported)
	if release == "" {
		return ""
	}

	for _, tag := range versions {
		if releaseNumberRegexp.FindString(tag) == release {
			return tag
		}
	}

	return ""
}
