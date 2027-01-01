package workspace

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
)

// OriginAgentFolder is the origin of files inside the agent folder that belong to no mod.
const OriginAgentFolder = "agentFolder"

// listPlainFolders returns the folders of a workspace that are no mods, the agent folder first.
func listPlainFolders(
	documents string, record app.Workspace, records []app.Workspace,
) []app.PlainFolder {
	agentFolder := app.PlainFolder{
		ID:     OriginAgentFolder,
		Folder: resolveAgentFolder(documents, record, records),
		Color:  record.AgentFolderColor,
	}

	return append([]app.PlainFolder{agentFolder}, record.Folders...)
}

func resolveAgentFolder(documents string, record app.Workspace, records []app.Workspace) string {
	folder := resolveFolder(documents, record, records)

	return cmp.Or(record.AgentFolder, filepath.Join(folder, agentNotesFolder))
}

// AddFolder adds a folder that is no mod to a workspace. Where it is a link, or lies under one, the
// folder that the link leads to is added.
func (s *Service) AddFolder(workspaceID, folder string) error {
	records := s.Config.Config()
	record, _, _, err := findRecords(records, workspaceID)
	if err != nil {
		return err
	}

	folder = files.ResolveLinks(folder)
	if err := verifyFolder(s.Config.Folders.Documents, folder, record, records); err != nil {
		return err
	}

	return s.UpdateRecord(workspaceID, func(record *app.Workspace) error {
		colors := listColors(record.Mods)
		for _, added := range record.Folders {
			colors = append(colors, added.Color)
		}

		record.Folders = append(record.Folders, app.PlainFolder{
			ID: rand.Text(), Folder: folder, Color: resolveSlot(colors),
		})

		return nil
	})
}

// verifyFolder returns why a folder, whose links are resolved, cannot be added to a workspace, or
// nil.
func verifyFolder(
	documents, folder string, record app.Workspace, records app.Config,
) error {
	isAdded := slices.ContainsFunc(
		listPlainFolders(documents, record, records.Workspaces), func(added app.PlainFolder) bool {
			return files.FoldPath(files.ResolveLinks(added.Folder)) == files.FoldPath(folder)
		},
	)

	switch {
	case !files.IsFolder(folder):
		return fmt.Errorf("there is no folder %s", folder)

	case folder == filepath.Dir(folder):
		return fmt.Errorf("%s is a whole drive; pick a folder on it", folder)

	case isAdded:
		return fmt.Errorf("%s is in this workspace already", folder)

	case isInMod(record.Mods, folder):
		return fmt.Errorf("%s is the folder of a mod in this workspace, or inside one", folder)
	}

	if err := verifyModPaths(folder, record.Mods); err != nil {
		return err
	}

	return verifyOutsideInstalls(folder, records)
}

// verifyModPaths returns an error where a folder that is no mod holds one of mods, but the mod is
// recorded by a link that leads there. By the folder's path its files would seem to be the
// folder's, and an external mod's could be written.
func verifyModPaths(folder string, mods []app.Mod) error {
	resolved := files.ResolveLinks(folder)
	for _, mod := range mods {
		if files.IsWithin(resolved, files.ResolveLinks(mod.Folder)) && !files.IsWithin(folder, mod.Folder) {
			return fmt.Errorf("%s leads into %s, where its files would be the folder's", mod.Folder, folder)
		}
	}

	return nil
}

// verifyOutsideInstalls returns an error where a folder shares files with a recorded install or
// with a folder that Steam downloads Workshop items to.
func verifyOutsideInstalls(folder string, records app.Config) error {
	var taken []string
	for _, install := range records.Installs {
		taken = append(taken, install.Path)
	}

	for _, row := range game.ListGames() {
		taken = append(taken, row.ListWorkshopRoots()...)
	}

	folder = files.ResolveLinks(folder)
	for _, path := range taken {
		resolved := files.ResolveLinks(path)
		switch {
		case files.FoldPath(resolved) == files.FoldPath(folder):
			return fmt.Errorf("%s is a folder where PMT changes nothing", folder)

		case files.IsWithin(resolved, folder) || files.IsFolder(resolved) && files.IsWithin(folder, resolved):
			return fmt.Errorf("%s shares files with %s, where PMT changes nothing", folder, path)
		}
	}

	return nil
}

// verifyFolders is verifyOutsideInstalls for the added folders of workspaces.
func verifyFolders(workspaces []app.Workspace, records app.Config) error {
	for _, record := range workspaces {
		for _, folder := range record.Folders {
			if err := verifyOutsideInstalls(folder.Folder, records); err != nil {
				return fmt.Errorf("a folder of the workspace %s is in the way: %w", record.Name, err)
			}
		}
	}

	return nil
}

// findFolder returns the position of the folder that is at a path, or -1.
func findFolder(folders []app.PlainFolder, path string) int {
	return slices.IndexFunc(folders, func(folder app.PlainFolder) bool {
		return files.FoldPath(folder.Folder) == files.FoldPath(path)
	})
}

func isInMod(mods []app.Mod, folder string) bool {
	folder = files.ResolveLinks(folder)

	return slices.ContainsFunc(mods, func(mod app.Mod) bool {
		return files.IsWithin(files.ResolveLinks(mod.Folder), folder)
	})
}

// dropModFolders takes the folders that have become a mod's, or lie inside one, out of record.
func dropModFolders(record *app.Workspace) {
	record.Folders = slices.DeleteFunc(record.Folders, func(folder app.PlainFolder) bool {
		return isInMod(record.Mods, folder.Folder)
	})
}

// RemoveFolder takes a folder that is no mod out of a workspace, and leaves it on the disk.
func (s *Service) RemoveFolder(workspaceID, folderID string) error {
	return s.UpdateRecord(workspaceID, func(record *app.Workspace) error {
		record.Folders = slices.DeleteFunc(record.Folders, func(folder app.PlainFolder) bool {
			return folder.ID == folderID
		})

		return nil
	})
}

// CreateAgentFolder returns the open workspace's agent folder, creating and recording it when
// missing.
//
//wails:ignore
func (s *Service) CreateAgentFolder() (string, error) {
	if err := s.RecordFolder(); err != nil {
		return "", err
	}

	ws, err := s.OpenWorkspace()
	if err != nil {
		return "", err
	}

	folder := ws.AgentFolder()
	isNew := !files.IsFolder(folder)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}

	if isNew {
		ws.reportFolder(folder)
	}

	return folder, nil
}

func verifyAgentFolder(folder string, record app.Workspace, records app.Config) error {
	switch {
	case folder == "":
		return nil

	case isInMod(record.Mods, folder):
		return errors.New("the agent folder cannot be a mod's folder or inside one: the game would load what agents write")

	case findFolder(record.Folders, folder) >= 0:
		return fmt.Errorf("%s is in this workspace already", folder)

	case files.IsWithin(os.TempDir(), folder):
		return errors.New("the agent folder cannot be under the system's Temp folder: Claude reads no instructions there")
	}

	return verifyOutsideInstalls(folder, records)
}

// AgentFolder returns the folder that the workspace's agents start in, which may not exist yet.
func (w *Workspace) AgentFolder() string {
	return w.Folders[0].Folder
}

func (w *Workspace) lookupFolder(origin string) (app.PlainFolder, bool) {
	position := slices.IndexFunc(w.Folders, func(folder app.PlainFolder) bool {
		return folder.ID == origin
	})
	if position < 0 {
		return app.PlainFolder{}, false
	}

	return w.Folders[position], true
}

// locateInFolder fills in the place of a file in a folder that is no mod. The deepest one that
// holds the file has it.
func (w *Workspace) locateInFolder(place Place) Place {
	var holder app.PlainFolder
	for _, folder := range w.Folders {
		if len(folder.Folder) > len(holder.Folder) && files.IsWithin(folder.Folder, place.Path) {
			holder = folder
		}
	}

	if holder.ID == "" {
		return place
	}

	place.File, place.Root = newFolderFile(holder, place.Path), holder.Folder
	if parent, _, ok := strings.CutLast(place.RelativePath, "/"); ok {
		place.Folder = parent
	}

	if holder.ID == OriginAgentFolder && w.isGamePath(place.RelativePath) {
		place.Hiding, place.Language = game.HidingUnmounted, plainLanguage
	}

	return place
}

// isGamePath reports whether the game would load a file of a mod at a relative path.
func (w *Workspace) isGamePath(rel string) bool {
	file := game.File{RelativePath: rel, Format: game.Classify(rel)}
	_, hasDatabase := w.Schema.FindDatabase(file)

	return hasDatabase || file.Format == game.FormatLocalization || file.Format == game.FormatGUI
}

// findIgnoreRoot returns the folder from which .gitignore files hold for a path, or "" in a mod.
func (w *Workspace) findIgnoreRoot(path string) string {
	place := w.Locate(path)
	if _, ok := w.lookupFolder(place.Origin); ok {
		return place.Root
	}

	return ""
}

// newFolderFile returns a file of a folder that is no mod, where script is text like any other.
func newFolderFile(folder app.PlainFolder, path string) game.File {
	file, _ := game.NewFile(game.Root{Folder: folder.Folder, Origin: folder.ID}, path)
	if file.Format.IsText() && file.Format != game.FormatMarkdown {
		file.Format = game.FormatText
	}

	return file
}

// ListFolderFiles returns the files of one of w's Folders by path, but for those that git ignores,
// those in hidden folders, and those that a mod or another of the Folders has.
func (w *Workspace) ListFolderFiles(folder app.PlainFolder) []game.File {
	w.state.folderFilesMu.Lock()
	defer w.state.folderFilesMu.Unlock()

	if listed, ok := w.state.folderFiles[folder.ID]; ok {
		return listed
	}

	var listed []game.File
	isOther := func(path string) bool { return w.Current().Locate(path).Origin != folder.ID }
	isSkipped := func(path string) bool {
		return game.IsHiddenDir(filepath.Base(path)) || isOther(path)
	}
	_ = files.Walk(folder.Folder, folder.Folder, isSkipped,
		func(path string, entry fs.DirEntry) error {
			switch {
			case path == filepath.Clean(folder.Folder) && isOther(path):
				return fs.SkipAll // a mod has all of it

			// A file that OneDrive keeps is irregular.
			case entry.Type()&^fs.ModeIrregular == 0 && !files.IsLink(path, entry):
				listed = append(listed, newFolderFile(folder, path))
			}

			return nil
		},
	)
	w.state.folderFiles[folder.ID] = listed

	return listed
}

// dropFolderFiles has the files of a folder listed anew when they are next asked for.
func (w *Workspace) dropFolderFiles(folderID string) {
	w.state.folderFilesMu.Lock()
	defer w.state.folderFilesMu.Unlock()

	delete(w.state.folderFiles, folderID)
}

// putFolders puts the folders of a changed record in force. The frontend hears of one that leaves
// as of one deleted, since its files are none of the workspace's any more.
func (w *Workspace) putFolders(
	documents string, record app.Workspace, records []app.Workspace,
) {
	w.state.mu.Lock()
	next := w.Current().clone()
	before := next.Folders
	next.Folders = listPlainFolders(documents, record, records)
	next.CollectionFolder = resolveCollectionFolder(documents, record, records)
	w.state.current.Store(next)
	w.state.mu.Unlock()

	if slices.Equal(before, next.Folders) {
		return
	}

	var changes []FileChange
	for _, folder := range slices.Concat(before, next.Folders) {
		// What one folder gains or loses, another that holds it loses or gains.
		next.dropFolderFiles(folder.ID)
		wasListed := findFolder(before, folder.Folder) >= 0
		isListed := findFolder(next.Folders, folder.Folder) >= 0
		// EventFolderRenamed tells of one that got another path, which is not on the disk any more.
		if isListed != wasListed && files.IsFolder(folder.Folder) {
			changes = append(changes, FileChange{
				Path: folder.Folder, Deleted: wasListed, Plain: true, Root: true,
			})
		}
	}

	next.state.watcher.removeFolders(func(path string) bool {
		return next.Locate(path).Root == "" &&
			slices.ContainsFunc(before, func(folder app.PlainFolder) bool {
				return files.IsWithin(folder.Folder, path)
			})
	})
	go next.watchFolders()

	if len(changes) > 0 {
		application.Get().Event.Emit(EventFileChanged, changes)
	}
}

// watchFolders watches each of the Folders that is on the disk and not watched yet.
func (w *Workspace) watchFolders() {
	for _, folder := range w.Folders {
		if files.IsFolder(folder.Folder) && !w.state.watcher.isWatching(folder.Folder) {
			_ = w.state.watcher.addFolders(folder.Folder)
		}
	}
}

// followFolders watches the Folders and reports each that goes away or comes back, until w is
// closed. The watcher hears nothing of a folder that comes back, nor of one on a drive that is
// taken out.
func (w *Workspace) followFolders() {
	const interval = 2 * time.Second

	w.watchFolders()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-w.state.watcher.done:
			return

		case <-ticker.C:
			for _, folder := range w.Current().Folders {
				if files.IsFolder(folder.Folder) != w.state.watcher.isWatching(folder.Folder) {
					w.reportFolder(folder.Folder)
				}
			}
		}
	}
}

// reportFolder tells the frontend that a path went or came back, where one of the Folders is there.
func (w *Workspace) reportFolder(path string) {
	current := w.Current()
	position := findFolder(current.Folders, path)
	if position < 0 {
		return
	}

	folder := current.Folders[position]
	isGone := !files.IsFolder(folder.Folder)
	if isGone {
		current.state.watcher.removeFolders(func(path string) bool {
			return files.IsWithin(folder.Folder, path)
		})
	}

	current.watchFolders()
	if isGone == current.state.watcher.isWatching(folder.Folder) {
		return // it cannot be watched, and is no more use than before
	}

	current.dropFolderFiles(folder.ID)
	change := FileChange{Path: folder.Folder, Deleted: isGone, Plain: true, Root: true}
	application.Get().Event.Emit(EventFileChanged, []FileChange{change})
}
