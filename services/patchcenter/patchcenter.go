// Package patchcenter is the service of the Patch Center page.
//
// It gives the frontend the list of game versions and paired wiki patch notes
// ([Service.ListPatches]), the full patch record for one version ([Service.FindPatch]), the digest
// articles touching each mod in the open workspace ([Service.ListTies]), and a manual or background
// Modding Co-op digest refresh ([Service.Refresh]).
//
// Opening a workspace starts a background refresh that checks GitHub at most once per day and stops
// rechecking once the digest covers the installed version or the workspace closes. Saving new
// patches sends [EventUpdated]. A refresh is a job of [app.Jobs], which keeps the error of one that
// failed. The service never mutates mod files or descriptors on disk.
package patchcenter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

// EventUpdated is sent when a digest refresh saved new patches. It carries no data.
const EventUpdated = "patchcenter:updated"

const recheckInterval = 24 * time.Hour

func init() {
	application.RegisterEvent[application.Void](EventUpdated)
}

// Service fetches Modding Co-op digests, pairs game patches with wiki patch notes, and matches
// digest articles to workspace mods.
type Service struct {
	Workspace *workspace.Service
	Wiki      *wiki.Service
	Fetch     *fetch.Client
	Jobs      *app.Jobs

	mu        sync.Mutex
	stop      atomic.Pointer[context.CancelFunc]
	following sync.WaitGroup
}

// ServiceStartup starts and stops background digest rechecks as workspaces open and close.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	events := application.Get().Event
	events.On(workspace.EventOpened, func(*application.CustomEvent) {
		watching, stop := context.WithCancel(ctx)
		s.setStop(stop)
		s.following.Go(func() { s.watchDigest(watching) })
	})
	events.On(workspace.EventClosed, func(*application.CustomEvent) {
		s.setStop(nil)
	})

	return nil
}

// ServiceShutdown stops any running digest recheck and waits for it to finish.
func (s *Service) ServiceShutdown() error {
	s.setStop(nil)
	s.following.Wait()

	return nil
}

func (s *Service) setStop(stop context.CancelFunc) {
	if running := s.stop.Swap(&stop); running != nil && *running != nil {
		(*running)()
	}
}

func (s *Service) watchDigest(ctx context.Context) {
	for {
		_ = s.Refresh(ctx)

		// Asking for the workspace would wait for the next one to open, and a quit for this.
		if ctx.Err() != nil {
			return
		}

		ws, err := s.Workspace.OpenWorkspace()
		if err != nil || ws.Game.Digests == "" {
			return
		}

		hasPatch := slices.ContainsFunc(ws.Patches, func(gamePatch patch.Patch) bool {
			return !gamePatch.Local && game.IsInstalled(gamePatch.Version, ws.Installed)
		})
		if hasPatch {
			return
		}

		select {
		case <-ctx.Done():
			return

		case <-time.After(recheckInterval):
		}
	}
}

// Refresh checks the open workspace game's Modding Co-op digest repository for a newer commit,
// writes updated patches and dump caches, reloads workspace patches and emits [EventUpdated].
func (s *Service) Refresh(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil || ws.Game.Digests == "" {
		return err
	}

	job := app.Job{Kind: app.JobDigest, Title: "Modding Co-op digest"}

	return s.Jobs.Run(job, func(func(string, int)) error {
		isSaved, err := s.fetchPatches(ctx, ws)
		if !isSaved {
			return err
		}

		pmt := application.Get()
		if err != nil {
			pmt.Logger.Error("skip files of the digest", "error", err)
		}

		ws.LoadPatches()
		pmt.Event.Emit(EventUpdated)

		return nil
	})
}

func (s *Service) fetchPatches(ctx context.Context, ws *workspace.Workspace) (bool, error) {
	config := s.Workspace.Config
	folder := patch.ResolveFolder(config.Folders.App, ws.Game)
	installs := workspace.ListInstallVersions(config.Folders.Documents, config.Config(), ws.Game)
	if time.Since(patch.FindAsked(folder)) < recheckInterval {
		return false, nil
	}

	head, err := fetchHead(ctx, s.Fetch, ws.Game.Digests)
	if err != nil {
		return false, err
	}

	if patch.IsCurrent(folder, head, installs) {
		return false, patch.SetAsked(folder)
	}

	source, err := fetchArchive(ctx, s.Fetch, ws.Game.Digests)
	if err != nil {
		return false, err
	}

	patches, dumps, skipped := readArchive(source, ws.Game.Digests, ws.Schema, installs)
	if len(patches) == 0 {
		return false, errors.Join(
			skipped, fmt.Errorf("the digest %s holds no version", ws.Game.Digests),
		)
	}

	if err := patch.WriteDigest(folder, head, patches, dumps); err != nil {
		return false, err
	}

	return true, skipped
}

// ListedPatch pairs one game version in Patch Center with its wiki patch notes, release series,
// install status and matching own mods.
type ListedPatch struct {
	wiki.PatchNotes

	Release   string   `json:"release"`
	Known     bool     `json:"known"`
	Beta      bool     `json:"beta"`
	Installed bool     `json:"installed"`
	Mods      []string `json:"mods"`
}

// ListPatches returns every game version covered by the workspace's patches or the wiki's patch
// notes, newest first.
func (s *Service) ListPatches() ([]ListedPatch, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	var patchNotes []wiki.PatchNotes
	if s.Wiki != nil {
		patchNotes, err = s.Wiki.ListPatchNotes()
		if err != nil && !errors.Is(err, wiki.ErrNoListing) {
			return nil, err
		}
	}

	patches := ws.Patches
	paired := make(map[string]bool)
	var listed []ListedPatch
	for _, gamePatch := range patches {
		notesVersion := wiki.ResolvePatchNotes(gamePatch.Version)
		paired[notesVersion] = true

		item := ListedPatch{Known: true}
		position := slices.IndexFunc(patchNotes, func(entry wiki.PatchNotes) bool {
			return entry.Version == notesVersion
		})
		if position >= 0 {
			item.PatchNotes = patchNotes[position]
		}

		item.Version = gamePatch.Version
		listed = append(listed, item)
	}

	for _, entry := range patchNotes {
		if !paired[entry.Version] {
			listed = append(listed, ListedPatch{PatchNotes: entry})
		}
	}

	for position := range listed {
		item := &listed[position]
		item.Release = game.ResolveRelease(item.Version)
		item.Beta = patches.IsBeta(item.Version)
		item.Mods = []string{}
		item.Installed = game.IsInstalled(item.Version, ws.Installed)
		for _, mod := range ws.ListLoaded() {
			matches, _ := patch.MatchVersion(mod.Descriptor.SupportedVersion, item.Version)
			if matches && !mod.External {
				item.Mods = append(item.Mods, mod.ID)
			}
		}
	}

	slices.SortFunc(listed, func(first, second ListedPatch) int {
		return game.CompareVersions(second.Version, first.Version)
	})

	return listed, nil
}

// FindPatch returns the Patch for version in the open workspace, or a zero Patch when version's
// changes are unknown.
func (s *Service) FindPatch(version string) (patch.Patch, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return patch.Patch{}, err
	}

	position := slices.IndexFunc(ws.Patches, func(gamePatch patch.Patch) bool {
		return gamePatch.Version == version
	})
	if position < 0 {
		return patch.Patch{}, nil
	}

	return ws.Patches[position], nil
}

// Tie connects a patch article to a workspace mod whose files or keys the article touches.
type Tie struct {
	ModID    string `json:"modId"`
	Version  string `json:"version"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Breaking bool   `json:"breaking"`
	New      bool   `json:"new"`
	Count    int    `json:"count"`
}

// ListTies returns the patch articles touching each mod of the open workspace across the mod's
// applicable patch range.
func (s *Service) ListTies() ([]Tie, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	modIndex := ws.Index
	relsByMod := make(map[string][]string)
	for _, position := range modIndex.ListOwnFiles() {
		file := modIndex.Files[position]
		relsByMod[file.Origin] = append(
			relsByMod[file.Origin], strings.ToLower(file.StageRelativePath()),
		)
	}

	keyCounts := make(map[string]map[string]int)
	ties := []Tie{}
	for _, mod := range ws.ListLoaded() {
		for _, gamePatch := range ws.ListModPatches(mod.ID) {
			for _, article := range gamePatch.Articles {
				count := countMatchingFiles(relsByMod[mod.ID], article.Folders)
				for _, key := range article.Keys {
					count += countKeyOccurrences(ws.Schema, modIndex, keyCounts, key)[mod.ID]
				}

				if count > 0 {
					ties = append(ties, Tie{
						ModID:    mod.ID,
						Version:  gamePatch.Version,
						ID:       article.ID,
						Title:    article.Title,
						Breaking: article.Breaking,
						New:      article.New,
						Count:    count,
					})
				}
			}
		}
	}

	return ties, nil
}

func countKeyOccurrences(
	schema *lang.Schema,
	modIndex *index.Index,
	cached map[string]map[string]int,
	key string,
) map[string]int {
	if counts, ok := cached[key]; ok {
		return counts
	}

	counts := make(map[string]int)
	for _, database := range slices.Concat(modIndex.ListDatabases(key), lang.EffectTriggerDatabases) {
		defs := modIndex.ResolveLocal(
			schema, lang.Reference{Database: database, Name: key}, -1,
		)
		refs := modIndex.ListReferencesTo(schema, database, key)
		for _, site := range slices.Concat(defs, refs) {
			counts[modIndex.Files[site.File].Origin]++
		}
	}

	cached[key] = counts

	return counts
}

func countMatchingFiles(rels, folders []string) int {
	count := 0
	for _, rel := range rels {
		matches := slices.ContainsFunc(folders, func(folder string) bool {
			return strings.HasPrefix(rel, folder+"/")
		})
		if matches {
			count++
		}
	}

	return count
}
