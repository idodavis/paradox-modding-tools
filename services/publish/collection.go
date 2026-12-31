package publish

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unsafe"

	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// CollectionID stands in place of a mod's id for the collection of the open workspace.
const CollectionID = "collection"

// loadOrderHeading begins what PMT writes under a collection's description.
const loadOrderHeading = "[h2]Load Order[/h2]"

// findCollection returns a workspace's collection as a mod of the workspace's name, whose folder
// holds the listing itself.
func (s *Service) findCollection(ws *workspace.Workspace) (workspace.Mod, error) {
	records := s.Workspace.Config.Config().Workspaces
	position := slices.IndexFunc(records, func(record app.Workspace) bool {
		return record.ID == ws.ID
	})
	if position < 0 {
		return workspace.Mod{}, errors.New("the workspace of the collection is no longer in PMT")
	}

	collection := workspace.Mod{Mod: app.Mod{ID: CollectionID, Folder: ws.CollectionFolder}}
	collection.Descriptor.Name = records[position].Name

	return collection, nil
}

// recordFolder has the open workspace's own folder recorded before a collection is written there. A
// mod's listing is in the mod.
func (s *Service) recordFolder(modID string) error {
	if modID != CollectionID {
		return nil
	}

	return s.Workspace.RecordFolder()
}

// listCollectionMods returns the mods of a collection in load order. Two copies of one Workshop
// item stand in it once.
func listCollectionMods(mods []workspace.Mod) []Dependency {
	listed := []Dependency{}
	for _, mod := range mods {
		workshopID := mod.ResolveWorkshopID()
		isListed := workshopID != "" && slices.Contains(listWorkshopIDs(listed), workshopID)
		if mod.Disabled || isListed {
			continue
		}

		dependency := Dependency{Mod: mod.ID, Name: mod.Name(), WorkshopID: workshopID}
		if mod.Broken {
			dependency.MissingFolder = mod.Folder
		}

		listed = append(listed, dependency)
	}

	return listed
}

func listWorkshopIDs(dependencies []Dependency) []string {
	workshopIDs := []string{}
	for _, dependency := range dependencies {
		if dependency.WorkshopID != "" {
			workshopIDs = append(workshopIDs, dependency.WorkshopID)
		}
	}

	return workshopIDs
}

// addLoadOrder returns a description with the names of the mods on the Workshop under it.
func addLoadOrder(description string, mods []Dependency) string {
	var text strings.Builder
	if description = strings.TrimRight(description, "\r\n"); description != "" {
		text.WriteString(description + "\n\n")
	}

	text.WriteString(loadOrderHeading + "\n[olist]\n")
	for _, mod := range mods {
		if mod.WorkshopID != "" {
			text.WriteString("[*]")
			writeBBCodeText(&text, mod.Name)
			text.WriteString("\n")
		}
	}

	text.WriteString("[/olist]")

	return text.String()
}

// loadOrderRegexp matches the heading with the numbered list right after it. A heading without one
// is the user's own.
var loadOrderRegexp = regexp.MustCompile(
	`(?s)[\r\n]*` + regexp.QuoteMeta(loadOrderHeading) + `\s*\[olist\].*?\[/olist\]`,
)

// cutLoadOrder returns a description without the last list that addLoadOrder has put in it.
func cutLoadOrder(description string) string {
	matches := loadOrderRegexp.FindAllStringIndex(description, -1)
	if len(matches) == 0 {
		return description
	}

	last := matches[len(matches)-1]

	return strings.TrimLeft(description[:last[0]]+description[last[1]:], "\r\n")
}

// describeMissing says which mods an upload that ended early may have left out, or "" for none.
// Steam may still take the one that was on its way.
func describeMissing(workshopIDs []string, names map[string]string) string {
	const shown = 8
	if len(workshopIDs) == 0 {
		return ""
	}

	named := toNames(workshopIDs[:min(len(workshopIDs), shown)], names)
	if more := len(workshopIDs) - shown; more > 0 {
		named = append(named, fmt.Sprintf("%d more", more))
	}

	return "The collection may lack these mods: " + strings.Join(named, ", ") +
		". The next upload tries again."
}

// setMods gives a collection its mods in load order. Steam puts a mod in as the last, so each one
// from the first that stands elsewhere is taken out and put in again before the next. A mod that
// Steam refuses is passed over, and the error names each. Two in a row that were in it before are
// Steam's own trouble, and end the moving. It reports which mods are missing.
func (c *Client) setMods(
	id uint64, request CopyRequest, steam []string, progress func(Progress),
) error {
	const subject = "the collection's mod"
	takeOut := func(child string) error {
		return c.applyChanges([]string{child}, subject, request.Names, func(child uint64) uint64 {
			return api.removeDependency(c.ugc, id, child)
		}, removeDependencyResultID, dependencyResultBytes)
	}
	putIn := func(child string) error {
		return c.applyChanges([]string{child}, subject, request.Names, func(child uint64) uint64 {
			return api.addDependency(c.ugc, id, child)
		}, addDependencyResultID, dependencyResultBytes)
	}

	wanted := listWorkshopIDs(request.Listing.Dependencies)
	missing, unwanted := diffLists(wanted, steam)
	_, kept := diffLists(unwanted, steam)
	same := 0
	for same < min(len(kept), len(wanted)) && kept[same] == wanted[same] {
		same++
	}

	moved := wanted[same:]
	done, total := 0, len(unwanted)+len(moved)
	report := func() {
		progress(Progress{
			Step: UploadMods, Done: int64(done), Total: int64(total), Missing: missing,
		})
	}

	var errs []error
	for _, child := range unwanted {
		report()
		errs = append(errs, takeOut(child))
		done++
	}

	var refused []string // the mods just taken out that Steam refused in a row
	for _, child := range moved {
		if len(refused) == 2 {
			names := strings.Join(toNames(refused, request.Names), " and ")
			errs = append(errs, fmt.Errorf(
				"steam refused %s one after the other, so the rest was left as it was", names,
			))

			break
		}

		wasIn := slices.Contains(kept, child)
		if wasIn {
			missing = append(missing, child)
			report()
			if err := takeOut(child); err != nil {
				// It stays where it stands.
				missing = missing[:len(missing)-1]
				errs = append(errs, err)
				done++

				continue
			}
		}

		report()
		if err := putIn(child); err != nil {
			errs = append(errs, err)
			if wasIn {
				refused = append(refused, child)
			}
		} else {
			refused = nil
			missing = slices.DeleteFunc(missing, func(other string) bool { return other == child })
		}
		done++
	}

	report()

	return errors.Join(errs...)
}

// fetchTitles returns the titles of Workshop items by their id, without those Steam does not give.
func (c *Client) fetchTitles(workshopIDs []string) map[string]string {
	// Steam answers a query with at most 50 items.
	const page = 50

	titles := make(map[string]string)
	for some := range slices.Chunk(workshopIDs, page) {
		ids := make([]uint64, len(some))
		for position, workshopID := range some {
			ids[position], _ = toItemID(workshopID)
		}

		query, err := c.runQuery(ids)
		if err != nil {
			continue // an id stands in place of the title
		}

		for position, workshopID := range some {
			raw := make([]byte, detailsBytes)
			if api.getQueryResult(c.ugc, query, uint32(position), unsafe.Pointer(&raw[0])) &&
				toResultError(raw, detailsResult) == nil {
				titles[workshopID] = decodeDetails(raw).Title
			}
		}

		api.releaseQuery(c.ugc, query)
	}

	return titles
}
