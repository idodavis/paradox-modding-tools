package publish

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// Snapshot records the SHA-256 hashes and download folder of a Steam Workshop item's files.
type Snapshot struct {
	WorkshopID string            `json:"workshopId"`
	UpdatedAt  time.Time         `json:"updatedAt"`
	Folder     string            `json:"folder"`
	Files      map[string]string `json:"files"`
}

// Details holds the metadata Steam reports for a Workshop item.
type Details struct {
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Visibility   string    `json:"visibility"`
	Owned        bool      `json:"owned"`
	Tags         []string  `json:"tags"`
	Previews     []Preview `json:"previews"`
	DLC          []string  `json:"dlc"`
	DLCCount     int       `json:"dlcCount"`
	Dependencies []string  `json:"dependencies"`

	// Titles are of the mods of a collection, by their id.
	Titles map[string]string `json:"titles,omitempty"`
}

// Difference describes one listing metadata or file difference between the next upload and Steam.
type Difference struct {
	Field        string   `json:"field"`
	RelativePath string   `json:"relativePath,omitempty"`
	Status       string   `json:"status"`
	Before       string   `json:"before,omitempty"`
	After        string   `json:"after,omitempty"`
	Added        []string `json:"added,omitempty"`
	Removed      []string `json:"removed,omitempty"`
	Gained       int      `json:"gained"`
	Lost         int      `json:"lost"`
}

// Comparison summarizes all listing and file differences between the next upload and Steam.
type Comparison struct {
	Listing   []Difference `json:"listing"`
	Files     []Difference `json:"files"`
	Upload    Upload       `json:"upload"`
	CheckedAt time.Time    `json:"checkedAt"`
	Steam     *Details     `json:"steam,omitempty"`
	Folder    string       `json:"folder"` // where Steam keeps its copy of the files, or ""
	Reason    string       `json:"reason"`
	Status    string       `json:"status"`
}

const (
	statusNew     = "new"
	statusUnknown = "unknown"
	statusSame    = "same"
	statusChanged = "changed"

	changeAdded   = "added"
	changeChanged = "changed"
	changeRemoved = "removed"
)

var blankLines = regexp.MustCompile(`\n{2,}`)

// CompareUpload compares modID's listing and next upload files against the cached or freshly
// queried Steam Workshop item.
func (s *Service) CompareUpload(modID, listingKey string) (Comparison, error) {
	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return Comparison{}, err
	}

	src, upload, err := s.openUpload(ws, mod, listing)
	if err != nil {
		return Comparison{}, err
	}
	defer func() { _ = src.close() }()

	comparison := Comparison{
		Listing: []Difference{},
		Files:   []Difference{},
		Upload:  upload,
		Status:  statusNew,
	}
	if listing.WorkshopID == "" {
		return comparison, nil
	}

	answer := s.resolveAnswer(ws, listing)
	comparison.Steam = answer.Steam
	comparison.Reason = answer.Reason
	comparison.CheckedAt = answer.CheckedAt
	if answer.Steam != nil {
		gallery := loadGallery(s.Workspace.Config.Folders.Cache, listing.WorkshopID)
		if answer.Steam.UpdatedAt.After(gallery.SentAt) {
			gallery = sentGallery{}
		}

		replaced, err := listReplaced(gallery, listing.Previews)
		if err != nil {
			return Comparison{}, err
		}

		names := sync.OnceValue(func() map[string]string { return s.listSteamNames(ws) })
		comparison.Listing = compareListing(
			listing, *answer.Steam, s.listRemovable(ws), replaced, names,
		)
	}

	if answer.Reason == "" && !listing.Collection {
		comparison.Files, comparison.Folder, err = s.compareFiles(ws, listing, src, upload)
		if err != nil {
			return Comparison{}, err
		}
	}

	comparison.Status = toComparisonStatus(comparison)

	return comparison, nil
}

// FetchItem invalidates any cached Steam answer for modID's listing and runs a fresh comparison.
func (s *Service) FetchItem(modID, listingKey string) (Comparison, error) {
	listing, err := s.ReadListing(modID, listingKey)
	if err != nil {
		return Comparison{}, err
	}

	s.removeAnswer(listing.WorkshopID)

	return s.CompareUpload(modID, listingKey)
}

// CompareFile returns the Steam text and next-upload text of rel for side-by-side comparison.
func (s *Service) CompareFile(modID, listingKey, rel string) ([]string, error) {
	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return nil, err
	}

	src, err := s.openArchive(ws, mod, listing)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.close() }()

	snapshot, err := s.loadSnapshot(ws, listing.WorkshopID)
	if err != nil {
		return nil, err
	}

	steamText, err := files.ReadOptionalText(files.Join(snapshot.Folder, rel))
	if err != nil {
		return nil, err
	}

	text, err := src.readOptionalText(rel)
	if err != nil {
		return nil, err
	}

	return []string{steamText.Text, text.Text}, nil
}

func (s *Service) resolveAnswer(ws *workspace.Workspace, listing Listing) Comparison {
	s.mu.Lock()
	answer, ok := s.answers[listing.WorkshopID]
	s.mu.Unlock()
	if ok {
		return answer
	}

	shared, _, _ := s.flight.Do(listing.WorkshopID, func() (any, error) {
		return s.fetchAnswer(ws, listing), nil
	})
	answer, _ = shared.(Comparison)

	return answer
}

func (s *Service) fetchAnswer(ws *workspace.Workspace, listing Listing) Comparison {
	answer := Comparison{CheckedAt: time.Now()}
	request, err := s.buildCopyRequest(ws)
	if err == nil {
		request.WorkshopID, request.Listing = listing.WorkshopID, listing

		var details Details
		err = startCopy(context.Background(), detailsFlag, request, func(line string) {
			_ = json.Unmarshal([]byte(line), &details)
		})
		if err == nil {
			answer.Steam = &details
			request.UpdatedAt = details.UpdatedAt
		}

		if err == nil && !listing.Collection {
			err = refreshSnapshot(s.Workspace.Config.Folders.Cache, request)
		}
	}

	if err != nil {
		answer.Reason = err.Error()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.answers == nil {
		s.answers = make(map[string]Comparison)
	}

	s.answers[listing.WorkshopID] = answer

	return answer
}

func (s *Service) removeAnswer(workshopID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.answers, workshopID)
}

func refreshSnapshot(cacheFolder string, request CopyRequest) error {
	snapshot, ok := lookupSnapshot(cacheFolder, request.WorkshopID)
	if ok && snapshot.UpdatedAt.Equal(request.UpdatedAt) {
		return nil
	}

	return startCopy(context.Background(), downloadFlag, request, nil)
}

func (s *Service) listSteamNames(ws *workspace.Workspace) map[string]string {
	names := make(map[string]string)
	for _, mod := range s.Workspace.ListModsOf(ws) {
		names[mod.ResolveWorkshopID()] = mod.Name()
	}

	dlcs, _ := s.ListDLC()
	for _, dlc := range dlcs {
		names[dlc.ID] = dlc.Name
	}

	return names
}

func compareListing(
	listing Listing, details Details, modIDs, replaced []string, names func() map[string]string,
) []Difference {
	differences := []Difference{}
	if listing.Title != details.Title {
		differences = append(differences, Difference{
			Field:  "title",
			Status: changeChanged,
			Before: details.Title,
			After:  listing.Title,
		})
	}

	before, after := toPlainLines(details.Description), toPlainLines(listing.Description)
	if listing.Description != "" && before != after {
		gained, lost := files.CountLines(toParagraphs(before), toParagraphs(after))
		differences = append(differences, Difference{
			Field:  "description",
			Status: changeChanged,
			Before: before,
			After:  after,
			Gained: gained,
			Lost:   lost,
		})
	}

	return append(differences, compareLists(listing, details, modIDs, replaced, names)...)
}

func compareLists(
	listing Listing, details Details, modIDs, replaced []string, names func() map[string]string,
) []Difference {
	tagsAdded, tagsRemoved := diffTags(toSentTags(listing), details.Tags)
	labelsAdded, labelsRemoved := diffPreviewLabels(listing.Previews, details.Previews)
	dlcAdded, dlcRemoved := diffDLC(listing.DLC, details)
	requiredAdded, requiredRemoved := diffRequired(listing.Dependencies, details.Dependencies, modIDs)

	// The mods of a collection have an order, and all that are not in the list go.
	requiredField, order := "dependencies", []string(nil)
	if listing.Collection {
		requiredField, order = "mods", listWorkshopIDs(listing.Dependencies)
		requiredAdded, requiredRemoved = diffLists(order, details.Dependencies)
	}

	var dlcExtra []string
	if missing := details.DLCCount - len(details.DLC); missing > 0 {
		dlcExtra = []string{fmt.Sprintf("and %d more that Steam did not list", missing)}
	}

	lists := []struct {
		field                                  string
		steam, added, removed, replaced, extra []string
		order                                  []string // nil for a list without one
		known, named                           bool
	}{
		{"tags", details.Tags, tagsAdded, tagsRemoved, nil, nil, nil, true, false},
		{"previews", listPreviewLabels(details.Previews), labelsAdded, labelsRemoved, replaced, nil, nil, true, false},
		{"dlc", details.DLC, dlcAdded, dlcRemoved, nil, dlcExtra, nil, details.DLC != nil, true},
		{requiredField, details.Dependencies, requiredAdded, requiredRemoved, nil, nil, order, details.Dependencies != nil, true},
	}

	differences := []Difference{}
	for _, row := range lists {
		kept := slices.DeleteFunc(slices.Clone(row.steam), func(entry string) bool {
			return slices.Contains(row.removed, entry)
		})
		var renamed []string
		for position, entry := range kept {
			if slices.Contains(row.replaced, entry) {
				kept[position] = entry + " (replaced)"
				renamed = append(renamed, kept[position])
			}
		}

		after := slices.Concat(kept, row.added)
		row.added = slices.Concat(renamed, row.added)
		isMoved := row.order != nil && !slices.Equal(row.steam, row.order)
		if !row.known || len(row.added)+len(row.removed) == 0 && !isMoved {
			continue
		}

		if row.order != nil {
			after = row.order
		}

		if row.named {
			// Steam names the mods of a collection that are not in the workspace.
			lookup := maps.Clone(names())
			for id, title := range details.Titles {
				lookup[id] = cmp.Or(lookup[id], title)
			}

			row.steam, after = toNames(row.steam, lookup), toNames(after, lookup)
			row.added, row.removed = toNames(row.added, lookup), toNames(row.removed, lookup)
		}

		differences = append(differences, Difference{
			Field:   row.field,
			Status:  changeChanged,
			Before:  strings.Join(slices.Concat(row.steam, row.extra), "\n"),
			After:   strings.Join(slices.Concat(after, row.extra), "\n"),
			Added:   row.added,
			Removed: row.removed,
		})
	}

	return differences
}

func toNames(ids []string, names map[string]string) []string {
	named := make([]string, len(ids))
	for position, id := range ids {
		named[position] = cmp.Or(names[id], id)
	}

	return named
}

func listPreviewLabels(previews []Preview) []string {
	labels := make([]string, len(previews))
	for position, preview := range previews {
		labels[position] = toPreviewLabel(preview)
	}

	return labels
}

func toPlainLines(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for position, line := range lines {
		lines[position] = strings.TrimRight(line, " \t")
	}

	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func toParagraphs(text string) string {
	paragraphs := blankLines.Split(text, -1)
	for position, paragraph := range paragraphs {
		paragraphs[position] = strings.ReplaceAll(paragraph, "\n", " ")
	}

	return strings.Join(paragraphs, "\n")
}

// compareFiles returns how an upload's files differ from Steam's, and the folder of Steam's copy.
func (s *Service) compareFiles(
	ws *workspace.Workspace, listing Listing, src uploadArchive, upload Upload,
) ([]Difference, string, error) {
	snapshot, err := s.loadSnapshot(ws, listing.WorkshopID)
	if err != nil {
		return nil, "", err
	}

	maps.DeleteFunc(snapshot.Files, func(rel, _ string) bool {
		_, ignored := findExclusion(upload.IgnoreRules, rel)

		return ignored
	})

	differences := []Difference{}
	descriptor, _ := game.ReadDescriptor(ws.Game, snapshot.Folder)
	if descriptor.Version != listing.Version {
		differences = append(differences, Difference{
			Field:  "version",
			Status: changeChanged,
			Before: descriptor.Version,
			After:  listing.Version,
		})
	}

	hashes := s.buildUploadHashes(src, upload.Files)
	rels := slices.Concat(
		slices.Collect(maps.Keys(hashes)),
		slices.Collect(maps.Keys(snapshot.Files)),
	)
	slices.Sort(rels)
	rels = slices.Compact(rels)

	for _, rel := range rels {
		hash, ours := hashes[rel]
		last, theirs := snapshot.Files[rel]
		difference := Difference{Field: "file", RelativePath: rel}
		switch {
		case !theirs:
			difference.Status = changeAdded

		case !ours:
			difference.Status = changeRemoved

		case hash != last:
			difference.Status = changeChanged

		default:
			continue
		}

		if game.Classify(rel).IsText() {
			counts := s.countLineChange(files.Join(snapshot.Folder, rel), last, src, rel, hash)
			difference.Gained, difference.Lost = counts.Gained, counts.Lost
		}

		differences = append(differences, difference)
	}

	return differences, snapshot.Folder, nil
}

func (s *Service) buildUploadHashes(src uploadArchive, list []game.File) map[string]string {
	cacheKeys := make([]string, len(list))
	for position, file := range list {
		cacheKeys[position] = src.hashCacheKey(file)
	}

	hashes := make(map[string]string, len(list))
	var changed []game.File
	s.mu.Lock()
	for position, file := range list {
		if hash, ok := s.hashes[cacheKeys[position]]; ok && cacheKeys[position] != "" {
			hashes[file.RelativePath] = hash
		} else {
			changed = append(changed, file)
		}
	}
	s.mu.Unlock()

	fresh := buildHashes(src, changed)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.hashes == nil {
		s.hashes = make(map[string]string)
	}

	for position, file := range list {
		if hash, ok := fresh[file.RelativePath]; ok {
			hashes[file.RelativePath] = hash
			if cacheKeys[position] != "" {
				s.hashes[cacheKeys[position]] = hash
			}
		}
	}

	return hashes
}

func (s *Service) countLineChange(
	steamFile, steamHash string, src uploadArchive, rel, hash string,
) Difference {
	cacheKey := steamHash + " " + hash
	s.mu.Lock()
	counts, ok := s.lines[cacheKey]
	s.mu.Unlock()
	if ok {
		return counts
	}

	steamText, _ := files.ReadOptionalText(steamFile)
	var text files.Text
	if hash != "" {
		text, _ = src.readOptionalText(rel)
	}

	counts.Gained, counts.Lost = files.CountLines(steamText.Text, text.Text)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lines == nil {
		s.lines = make(map[string]Difference)
	}

	s.lines[cacheKey] = counts

	return counts
}

func toComparisonStatus(comparison Comparison) string {
	switch {
	case comparison.Reason != "":
		return statusUnknown

	case len(comparison.Listing)+len(comparison.Files) == 0:
		return statusSame
	}

	return statusChanged
}

func (s *Service) loadSnapshot(
	ws *workspace.Workspace, workshopID string,
) (Snapshot, error) {
	cacheFolder := s.Workspace.Config.Folders.Cache
	snapshot, ok := lookupSnapshot(cacheFolder, workshopID)
	if !ok {
		return Snapshot{}, errors.New(
			"PMT has not read the item's files from Steam: check again to download them",
		)
	}

	if files.IsFolder(snapshot.Folder) {
		return snapshot, nil
	}

	request, err := s.buildCopyRequest(ws)
	if err != nil {
		return Snapshot{}, err
	}

	request.WorkshopID, request.UpdatedAt = workshopID, snapshot.UpdatedAt
	if err := startCopy(context.Background(), downloadFlag, request, nil); err != nil {
		return Snapshot{}, err
	}

	snapshot, _ = lookupSnapshot(cacheFolder, workshopID)

	return snapshot, nil
}

func lookupSnapshot(cacheFolder, workshopID string) (Snapshot, bool) {
	snapshot, err := app.ReadJSON[Snapshot](resolveSnapshotPath(cacheFolder, workshopID))

	return snapshot, err == nil && workshopID != "" && snapshot.WorkshopID == workshopID
}

func resolveSnapshotPath(cacheFolder, workshopID string) string {
	return filepath.Join(cacheFolder, snapshotPrefix+workshopID+".json")
}

func buildHashes(src uploadArchive, list []game.File) map[string]string {
	hashes := make([]string, len(list))
	var group errgroup.Group
	group.SetLimit(files.Workers)
	for position, file := range list {
		group.Go(func() error {
			handle, err := src.open(file.RelativePath)
			if err != nil {
				return nil
			}

			digest := sha256.New()
			_, err = io.Copy(digest, handle)
			_ = handle.Close()
			if err == nil {
				hashes[position] = hex.EncodeToString(digest.Sum(nil))
			}

			return nil
		})
	}

	_ = group.Wait()

	byRel := make(map[string]string, len(list))
	for position, file := range list {
		byRel[file.RelativePath] = hashes[position]
	}

	return byRel
}
