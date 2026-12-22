package files

import (
	"cmp"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/match"
)

// Mounts are the files of a list of roots in load order, and which one the game reads at each
// path. A file keeps its position in Files across Copy and Filter, so that a position names one
// file in each.
type Mounts struct {
	Roots []Root

	// Files are the roots' files, root by root. A file Remove took out keeps its position, and
	// IsListed tells it apart.
	Files []File

	// positions holds the position in Files of each listed file, by its folded path.
	positions map[string]int32

	// atPath holds, by a folded path below the stage, the positions of the files the game finds
	// there, in load order.
	atPath map[string][]int32

	// places holds where the game mounts each file, by its position.
	places []place

	// rootPaths holds each root's folded path, with a slash at its end.
	rootPaths []string

	// origins holds the ids of the mods Filter kept. It is nil for every mod.
	origins map[string]struct{}

	// vanillaFolders holds the first folder of each of the game's files below its stage, folded.
	vanillaFolders map[string]struct{}
}

// Mount lists the files of roots and returns their mounts. It returns an error where a root cannot
// be read.
func Mount(roots []Root) (*Mounts, error) {
	return new(Mounts).Mount(roots)
}

// NewMounts returns the mounts of roots and the files Mount listed for them, as a cache keeps
// them.
func NewMounts(roots []Root, list []File) *Mounts {
	m := &Mounts{
		Roots:          roots,
		Files:          list,
		positions:      make(map[string]int32, len(list)),
		atPath:         make(map[string][]int32, len(list)),
		places:         make([]place, len(list)),
		rootPaths:      listRootPaths(roots),
		vanillaFolders: map[string]struct{}{},
	}

	for position, file := range list {
		m.positions[file.FoldedPath] = int32(position)
		m.addPlace(int32(position))

		// A file listed by its path from an outer root, as a DLC's from the game's, names no folder
		// of the game's.
		filePlace := m.places[position]
		folder, _, nested := strings.Cut(filePlace.foldedPath, "/")
		inner := m.rootPaths[filePlace.root]+strings.ToLower(file.RelativePath) == file.FoldedPath
		if nested && inner && file.Origin == OriginVanilla {
			m.vanillaFolders[folder] = struct{}{}
		}
	}

	return m
}

// Mount returns new mounts that add the given roots after these, so that a file's position means
// the same in both. A file below a root inside another given root is listed once, under the inner
// one. It returns an error where a root cannot be read.
func (m *Mounts) Mount(roots []Root) (*Mounts, error) {
	rootPaths := listRootPaths(roots)
	var list []File

	for position, root := range roots {
		walked, err := Walk(root)
		if err != nil {
			return nil, err
		}

		for _, file := range walked {
			if inner, ok := findRoot(rootPaths, file.FoldedPath); ok && inner == position {
				list = append(list, file)
			}
		}
	}

	return NewMounts(slices.Concat(m.Roots, roots), slices.Concat(m.Files, list)), nil
}

// FindFile returns the position of the listed file at a path, and false where none is listed.
func (m *Mounts) FindFile(path string) (int32, bool) {
	position, ok := m.positions[FoldPath(path)]

	return position, ok
}

// IsListed reports whether a file is listed: Remove has not taken it out.
func (m *Mounts) IsListed(position int32) bool {
	listed, ok := m.positions[m.Files[position].FoldedPath]

	return ok && listed == position
}

// FindRoot returns the innermost root that holds a path, and false where none does.
func (m *Mounts) FindRoot(path string) (Root, bool) {
	position, ok := findRoot(m.rootPaths, FoldPath(path)+"/")
	if !ok {
		return Root{}, false
	}

	return m.Roots[position], true
}

// FindLoaded returns the file the game reads at a relative path, and the files it hides. It returns
// false where the game reads none.
func (m *Mounts) FindLoaded(relativePath string) (loaded File, hidden []File, ok bool) {
	foldedPath := m.toFoldedPath(relativePath)
	winner, ok := m.findLoaded(foldedPath)

	for _, position := range m.atPath[foldedPath] {
		if position != winner && m.isMounted(position) {
			hidden = append(hidden, m.Files[position])
		}
	}

	if !ok {
		return File{}, hidden, false
	}

	return m.Files[winner], hidden, true
}

// FindHiding returns why the game does not read a file, and false for a file it reads or one not
// listed.
func (m *Mounts) FindHiding(position int32) (Hiding, bool) {
	switch {
	case m.IsUnmounted(position):
		return Hiding{HidingRule: HidingUnmounted}, true
	case !m.isMounted(position):
		return Hiding{}, false
	}

	if mod, ok := m.FindReplacingMod(position); ok {
		return Hiding{HidingRule: HidingReplacePath, Root: mod}, true
	}

	if winner, ok := m.findLoaded(m.places[position].foldedPath); ok && winner != position {
		return Hiding{HidingRule: HidingShadowed, Root: m.Roots[m.places[winner].root]}, true
	}

	return Hiding{}, false
}

// Has reports whether the mounts answer for a file: the game's own, or a mod's that Filter kept.
// Mounts never filtered answer for every file.
func (m *Mounts) Has(position int32) bool {
	origin := m.Files[position].Origin

	return origin == OriginVanilla || m.hasMod(origin)
}

// FindReplacingMod returns the root whose replace_path hides a file of the game's, and false where
// none does.
func (m *Mounts) FindReplacingMod(position int32) (Root, bool) {
	if m.Files[position].Origin != OriginVanilla {
		return Root{}, false
	}

	replacing, ok := m.findReplacing(m.places[position].foldedPath, 0)
	if !ok {
		return Root{}, false
	}

	return m.Roots[replacing], true
}

// IsReplacedLater reports whether a mod's file is in a folder a later mod's replace_path names. No
// source says whether that hides it, so the game is taken to read it.
func (m *Mounts) IsReplacedLater(position int32) bool {
	if m.Files[position].Origin == OriginVanilla {
		return false
	}

	filePlace := m.places[position]
	_, ok := m.findReplacing(filePlace.foldedPath, filePlace.root+1)

	return ok
}

// IsLoaded reports whether the game reads a file.
func (m *Mounts) IsLoaded(position int32) bool {
	winner, ok := m.findLoaded(m.places[position].foldedPath)

	return ok && winner == position
}

// IsUnmounted reports whether the game never mounts a file.
func (m *Mounts) IsUnmounted(position int32) bool {
	return m.places[position].unmounted
}

// IsVanillaFolder reports whether the game's own files lie under a file's first folder below its
// stage. A file in no folder lies under none.
func (m *Mounts) IsVanillaFolder(position int32) bool {
	folder, _, nested := strings.Cut(m.places[position].foldedPath, "/")
	_, ok := m.vanillaFolders[folder]

	return nested && ok
}

// ListLoaded returns the files of a format that the game reads below a folder, in the order of
// Files. An empty folder gives every one.
func (m *Mounts) ListLoaded(folder string, format Format) []File {
	folder = strings.ToLower(folder)
	var loaded []File

	for position, file := range m.Files {
		if file.Format == format && strings.HasPrefix(m.places[position].foldedPath, folder) &&
			m.IsLoaded(int32(position)) {
			loaded = append(loaded, file)
		}
	}

	return loaded
}

// ListRootFiles returns the listed files of the root at a position in Roots, in the order of
// Files, whether or not the game reads them. A file below a root inside another is the inner one's.
func (m *Mounts) ListRootFiles(root int) []File {
	var list []File
	for position, file := range m.Files {
		if m.places[position].root == root && m.IsListed(int32(position)) {
			list = append(list, file)
		}
	}

	return list
}

// CompareRoots orders two files by their roots' load order.
func (m *Mounts) CompareRoots(first, second int32) int {
	return cmp.Compare(m.places[first].root, m.places[second].root)
}

// ComparePaths orders two files by their paths below their stages, as the game loads them.
func (m *Mounts) ComparePaths(first, second int32) int {
	return CompareLoadOrder(m.Files[first].PathBelowStage(), m.Files[second].PathBelowStage())
}

// SearchFiles returns up to a limit of the listed files that fit and whose relative paths fit a
// search, the best first, and of two that fit it alike the one of the root loaded later, so a
// mod's before the game's. A hit's ranges are its relative path's.
func (m *Mounts) SearchFiles(search match.Search, fits func(file File) bool, limit int) []match.Hit[File] {
	listed := func(yield func(int32) bool) {
		for position, file := range m.Files {
			if m.IsListed(int32(position)) && fits(file) && !yield(int32(position)) {
				return
			}
		}
	}
	listTexts := func(position int32) []string { return []string{m.Files[position].RelativePath} }
	compare := func(position, other int32) int { return m.CompareRoots(other, position) }

	var hits []match.Hit[File]
	for _, hit := range match.List(search, listed, listTexts, compare, limit) {
		hits = append(hits, match.Hit[File]{Choice: m.Files[hit.Choice], Fit: hit.Fit, Ranges: hit.Ranges})
	}

	return hits
}

// Filter returns a copy that answers for the game's files and the given mods' only. It shares the
// rest with the original.
func (m *Mounts) Filter(origins []string) *Mounts {
	filtered := *m
	filtered.origins = make(map[string]struct{}, len(origins))

	for _, origin := range origins {
		filtered.origins[origin] = struct{}{}
	}

	return &filtered
}

// Refresh returns the mounts after changes on disk, and each file at and below the paths that
// changed: first those that are gone, which the returned mounts do not list, then those on disk, as
// they are now. The mounts it is called on stay as they are.
func (m *Mounts) Refresh(changes []FileChange) (refreshed *Mounts, changed []File) {
	changedPaths, onDisk := map[string]bool{}, map[string]File{}
	for _, fileChange := range changes {
		changedPaths[FoldPath(fileChange.Path)] = true
		for _, file := range m.walkChanged(fileChange.Path) {
			onDisk[file.FoldedPath] = file
		}
	}

	refreshed = m.Copy()
	for position, file := range m.Files {
		_, isOnDisk := onDisk[file.FoldedPath]
		if !isOnDisk && m.IsListed(int32(position)) && isBelowAny(changedPaths, file.FoldedPath) {
			refreshed.Remove(file.FoldedPath)
			changed = append(changed, file)
		}
	}

	for _, foldedPath := range slices.Sorted(maps.Keys(onDisk)) {
		refreshed.Add(onDisk[foldedPath])
		changed = append(changed, onDisk[foldedPath])
	}

	return refreshed, changed
}

// ListDiskChanges returns each file of the roots at the given positions that is gone, is new, or
// has another size or time than it was listed with, ordered by path. It returns an error where a
// root cannot be read.
func (m *Mounts) ListDiskChanges(roots []int) ([]FileChange, error) {
	var changes []FileChange
	onDisk, walkedRoots := map[string]bool{}, map[string]bool{}

	for _, root := range roots {
		foldedRoot := FoldPath(m.Roots[root].Folder)
		if isBelowAny(walkedRoots, foldedRoot) {
			continue // the walk of the root around it has listed its files
		}
		walkedRoots[foldedRoot] = true

		walked, err := Walk(m.Roots[root])
		if err != nil {
			return nil, err
		}

		for _, file := range walked {
			onDisk[file.FoldedPath] = true
			position, isListed := m.positions[file.FoldedPath]
			if !isListed || m.Files[position].Size != file.Size || m.Files[position].ChangedAt != file.ChangedAt {
				changes = append(changes, FileChange{Path: file.Path})
			}
		}
	}

	for position, file := range m.Files {
		isWanted := slices.Contains(roots, m.places[position].root) && m.IsListed(int32(position))
		if isWanted && !onDisk[file.FoldedPath] {
			changes = append(changes, FileChange{Path: file.Path, Deleted: true})
		}
	}

	slices.SortFunc(changes, func(first, second FileChange) int { return strings.Compare(first.Path, second.Path) })

	return changes, nil
}

// Add lists a file and returns its position in Files. A path that is listed, or was before Remove
// took it out, keeps its position, and any other goes at the end.
func (m *Mounts) Add(file File) int32 {
	atPath := m.atPath[strings.ToLower(file.PathBelowStage())]
	isSame := func(position int32) bool { return m.Files[position].FoldedPath == file.FoldedPath }
	position := int32(len(m.Files))
	if same := slices.IndexFunc(atPath, isSame); same >= 0 {
		position = atPath[same]
		m.Files[position] = file
	} else {
		m.Files = append(m.Files, file)
		m.places = append(m.places, place{})
		m.addPlace(position)
	}

	m.positions[file.FoldedPath] = position

	return position
}

// Remove takes the file at a folded path out of the listed files. It keeps its position in Files.
func (m *Mounts) Remove(foldedPath string) {
	delete(m.positions, foldedPath)
}

// Copy returns a copy that Add and Remove can change while the original is read.
func (m *Mounts) Copy() *Mounts {
	copied := *m
	copied.Files = slices.Clone(m.Files)
	copied.places = slices.Clone(m.places)
	copied.positions = maps.Clone(m.positions)
	copied.atPath = maps.Clone(m.atPath)

	return &copied
}

// walkChanged returns the files on disk at and below a path that changed, each as a file of the
// innermost root that holds it. It returns none where no root holds the path, or a walk of the root
// passes over it.
func (m *Mounts) walkChanged(path string) []File {
	root, ok := m.FindRoot(path)
	onDisk, err := os.Stat(path)
	if !ok || err != nil {
		return nil
	}

	relativePath, _ := ToRelativePath(root.Folder, path)
	folders := strings.Split(relativePath, "/")
	if !onDisk.IsDir() {
		folders = folders[:len(folders)-1]
	}

	if slices.ContainsFunc(folders, IsHiddenFolder) {
		return nil
	}

	if !onDisk.IsDir() {
		file, _ := ToFile(root, path)
		file.Size, file.ChangedAt = onDisk.Size(), onDisk.ModTime().UnixNano()

		return []File{file}
	}

	// A folder that went since it changed has no files.
	walked, _ := Walk(Root{Folder: path})
	for position, below := range walked {
		fileRoot, _ := m.FindRoot(below.Path)
		file, _ := ToFile(fileRoot, below.Path)
		file.Size, file.ChangedAt = below.Size, below.ChangedAt
		walked[position] = file
	}

	return walked
}

// addPlace places one file and adds it to the files at its path. That list is replaced, not
// changed, since a copy may read it.
func (m *Mounts) addPlace(position int32) {
	file := m.Files[position]
	root, _ := findRoot(m.rootPaths, file.FoldedPath)
	stages := m.Roots[root].Stages

	filePlace := place{
		root:       root,
		foldedPath: strings.ToLower(file.PathBelowStage()),
		unmounted:  isUnmounted(file, stages),
	}
	if file.Stage != "" {
		filePlace.stage = 1 + slices.IndexFunc(stages, func(stage string) bool { return strings.EqualFold(stage, file.Stage) })
	}

	m.places[position] = filePlace

	atPath := m.atPath[filePlace.foldedPath]
	insertion, _ := slices.BinarySearchFunc(atPath, position, m.compareLoaded)
	m.atPath[filePlace.foldedPath] = slices.Concat(atPath[:insertion], []int32{position}, atPath[insertion:])
}

// compareLoaded orders two files as the game loads them.
func (m *Mounts) compareLoaded(first, second int32) int {
	firstPlace, secondPlace := m.places[first], m.places[second]

	return cmp.Or(
		cmp.Compare(firstPlace.root, secondPlace.root),
		cmp.Compare(firstPlace.stage, secondPlace.stage),
		cmp.Compare(first, second),
	)
}

// findLoaded returns the position of the last file at a folded path that is mounted and not
// hidden by a replace_path, and false where there is none.
func (m *Mounts) findLoaded(foldedPath string) (int32, bool) {
	for _, position := range slices.Backward(m.atPath[foldedPath]) {
		if _, replaced := m.FindReplacingMod(position); !replaced && m.isMounted(position) {
			return position, true
		}
	}

	return -1, false
}

func (m *Mounts) isMounted(position int32) bool {
	return m.IsListed(position) && !m.IsUnmounted(position) && m.Has(position)
}

// toFoldedPath returns where the game finds a relative path: folded, without its stage folder. It
// splits by the first root's stages, as every root of a game has the same.
func (m *Mounts) toFoldedPath(relativePath string) string {
	var stages []string
	if len(m.Roots) > 0 {
		stages = m.Roots[0].Stages
	}

	_, below := SplitStage(strings.ToLower(relativePath), stages)

	return below
}

func (m *Mounts) hasMod(origin string) bool {
	_, ok := m.origins[origin]

	return m.origins == nil || ok
}

// findReplacing returns the position of the first mod the mounts answer for, from a given root on,
// whose replace_path names the folder of a folded path exactly, not a folder above it. It returns
// false where there is none.
func (m *Mounts) findReplacing(foldedPath string, start int) (int, bool) {
	folder := path.Dir(foldedPath)
	if folder == "." {
		folder = ""
	}

	for position := start; position < len(m.Roots); position++ {
		if m.hasMod(m.Roots[position].Origin) && replaces(m.Roots[position], folder) {
			return position, true
		}
	}

	return 0, false
}

// A place is where the game mounts one file.
type place struct {
	root int

	// stage is 0 for none, else 1 and up in mount order.
	stage int

	// foldedPath is the file's path below its stage, folded: where the game finds it.
	foldedPath string

	unmounted bool
}

// A Hiding is why the game does not read a file: the rule that hides it, and the root that does.
type Hiding struct {
	HidingRule HidingRule `json:"hidingRule"`

	// Root is the root whose later copy or replace_path hides the file. It is the zero Root for a
	// file the game never mounts.
	Root Root `json:"root"`
}

// A HidingRule is one of the ways the game hides a file.
type HidingRule string

const (
	// HidingShadowed is a later copy of the file at the same path.
	HidingShadowed HidingRule = "shadowed"

	// HidingReplacePath is a mod's replace_path that names the file's folder.
	HidingReplacePath HidingRule = "replace_path"

	// HidingUnmounted is a mod's file outside every stage of a game with stages.
	HidingUnmounted HidingRule = "unmounted"
)

// CompareLoadOrder orders two relative paths as the game loads them: a folder's files before its
// subfolders', then names byte by byte, with case.
func CompareLoadOrder(first, second string) int {
	for {
		firstHead, firstRest, firstMore := strings.Cut(first, "/")
		secondHead, secondRest, secondMore := strings.Cut(second, "/")

		switch {
		case firstMore != secondMore:
			if firstMore {
				return 1
			}

			return -1

		case firstHead != secondHead:
			return strings.Compare(firstHead, secondHead)

		case !firstMore:
			return 0
		}

		first, second = firstRest, secondRest
	}
}

func listRootPaths(roots []Root) []string {
	rootPaths := make([]string, len(roots))
	for position, root := range roots {
		rootPaths[position] = FoldPath(root.Folder) + "/"
	}

	return rootPaths
}

// findRoot returns the position of the innermost root that holds a folded path, and false where
// none does.
func findRoot(rootPaths []string, foldedPath string) (int, bool) {
	position, length, ok := 0, 0, false

	for other, rootPath := range rootPaths {
		if len(rootPath) > length && strings.HasPrefix(foldedPath, rootPath) {
			position, length, ok = other, len(rootPath), true
		}
	}

	return position, ok
}

// isBelowAny reports whether a folded path is one of the given ones, or is below one.
func isBelowAny(foldedPaths map[string]bool, foldedPath string) bool {
	for !foldedPaths[foldedPath] {
		folderEnd := strings.LastIndexByte(foldedPath, '/')
		if folderEnd < 0 {
			return false
		}

		foldedPath = foldedPath[:folderEnd]
	}

	return true
}

// isUnmounted reports whether the game never mounts a file: a mod's file outside every stage of a
// root that has stages.
func isUnmounted(file File, stages []string) bool {
	return len(stages) > 0 && file.Origin != OriginVanilla && file.Stage == ""
}

// replaces reports whether a root's replace_path names a folder.
func replaces(root Root, folder string) bool {
	for _, replacePath := range root.ReplacePaths {
		if _, below := SplitStage(strings.ToLower(strings.Trim(replacePath, "/")), root.Stages); below == folder {
			return true
		}
	}

	return false
}
