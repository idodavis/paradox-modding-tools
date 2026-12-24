package app

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// CodePage is the name of the page that has editor groups, which reads "Code" on screen.
const CodePage = "workbench"

// A Tab is one tab of an editor group, which shows what its id names among those of its type.
type Tab struct {
	// TabType is the row of the frontend's table of tabs that draws it, and ID what it shows of
	// that type: a file's path for TabFile, "" for TabCompare, which shows its Sides, and a
	// database's key for TabSheet.
	TabType TabType `json:"tabType"`
	ID      string  `json:"id"`

	// Sides are the two sides of a TabCompare, the left one first.
	Sides []CompareSide `json:"sides"`

	// Origin is the origin whose definitions a TabSheet lists.
	Origin string `json:"origin"`

	// View is how a TabFile shows its file: "" as its text, or ViewSheet or ViewRichText.
	View TabView `json:"view"`

	// IsPreview is whether the next tab opened as a preview takes its place.
	IsPreview bool `json:"isPreview"`
}

// A TabType is the type of a tab.
type TabType string

// The types of the tabs. Those of TabFile and TabCompare follow a file that moves and close with
// one that is gone. TabSheet is the Sheet of a database's definitions.
const (
	TabFile    TabType = "file"
	TabCompare TabType = "compare"
	TabSheet   TabType = "sheet"
)

// A TabView is how a TabFile shows its file, and "" as its text.
type TabView string

// The other views of a TabFile: the Sheet of a file's definitions, and a Markdown file's rich
// text.
const (
	ViewSheet    TabView = "sheet"
	ViewRichText TabView = "richText"
)

// A CompareSide is one side of a compare: a file's text as PMT has it open, as the disk holds it,
// or as git has it.
type CompareSide struct {
	Path     string `json:"path"`
	IsOnDisk bool   `json:"isOnDisk"`

	// Revision is where git has the text, as its service's ReadFile takes it, and "" for a side
	// that is not git's.
	Revision string `json:"revision"`
}

// An EditorGroup is one column of tabs.
type EditorGroup struct {
	// ID tells the editor group from the others of its app window, through every change.
	ID   int   `json:"id"`
	Tabs []Tab `json:"tabs"`

	// ActiveTab is the position of the tab that shows.
	ActiveTab int `json:"activeTab"`
}

// A SplitSide is the side of an editor group that a new one is made at.
type SplitSide string

// The sides. Left and right make a column of the editor group's row, top and bottom a row.
const (
	SideLeft   SplitSide = "left"
	SideRight  SplitSide = "right"
	SideTop    SplitSide = "top"
	SideBottom SplitSide = "bottom"
)

// OpenTabOptions say where OpenTab opens a tab.
type OpenTabOptions struct {
	// EditorGroup is the id of the editor group it opens in, and 0 for the active one.
	EditorGroup int `json:"editorGroup"`

	// Beside opens it in the editor group at the right of that one, made where there is none.
	Beside bool `json:"beside"`

	// Range is what the editor of a file's tab is to show, and nil for where it was.
	Range *jomini.Range `json:"range"`
}

// A TabMove says which tab MoveTab moves, and where to.
type TabMove struct {
	AppWindow   string `json:"appWindow"`
	EditorGroup int    `json:"editorGroup"`
	Position    int    `json:"position"`

	// ToEditorGroup is an editor group of ToAppWindow. With no ToSide the tab goes to ToPosition
	// among its tabs, and else into a new editor group at that side of it.
	ToAppWindow   string    `json:"toAppWindow"`
	ToEditorGroup int       `json:"toEditorGroup"`
	ToPosition    int       `json:"toPosition"`
	ToSide        SplitSide `json:"toSide"`
}

// A ShownRange is what EventRangeShown carries: the range of a file that the editor of its tab is
// to show, in one editor group of one app window.
type ShownRange struct {
	AppWindow   string       `json:"appWindow"`
	EditorGroup int          `json:"editorGroup"`
	Path        string       `json:"path"`
	Range       jomini.Range `json:"range"`
}

// A workspaceLayout is what a workspace has open, as its file keeps it: the main window's editor
// groups, and the app windows beside it.
type workspaceLayout struct {
	MainWindow AppWindow   `json:"mainWindow"`
	AppWindows []AppWindow `json:"appWindows"`
}

// OpenLayout closes the app windows that are open beside the main one, and opens what the
// workspace with an id had open when it was left: its app windows, and in each its tabs, but those
// of files that are gone. With the setting to open a workspace's files again off, no tab comes
// back. From then on each change is kept for that workspace. With the id "" it only closes, as
// where no workspace is open. A layout that cannot be read starts anew. It is an error where no
// workspace has the id, and where one of the app windows does not open.
func (s *Service) OpenLayout(workspaceID string) error {
	s.mu.Lock()
	open := s.appWindows
	s.mainWindow, s.appWindows, s.layoutPath = AppWindow{Name: MainWindowName}, nil, ""
	s.layoutCount++
	s.mu.Unlock()

	for _, appWindow := range open {
		if window, ok := s.app.Window.GetByName(appWindow.Name); ok {
			window.Close()
		}
	}
	if workspaceID == "" {
		s.app.Event.Emit(EventAppWindowsChanged)
		s.app.Event.Emit(EventLayoutChanged, MainWindowName)

		return nil
	}

	config := s.config.Config()
	workspace, err := config.LookupWorkspace(workspaceID)
	if err != nil {
		return err
	}

	path := filepath.Join(s.folders.Config, "layouts", workspaceID+".json")
	reopensFiles := ReadSetting[bool](ReopenFilesSetting, workspace.Settings, config.Settings)
	kept := s.readLayout(path, reopensFiles)

	s.mu.Lock()
	s.mainWindow, s.layoutPath = kept.MainWindow, path
	s.mu.Unlock()
	s.app.Event.Emit(EventLayoutChanged, MainWindowName)

	var errs []error
	for _, appWindow := range kept.AppWindows {
		errs = append(errs, s.OpenAppWindow(appWindow, nil))
	}

	return errors.Join(errs...)
}

// LookupAppWindow returns an app window by its name, the main one too, with its editor groups.
func (s *Service) LookupAppWindow(name string) (AppWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	appWindow, err := lookupAppWindow(listAppWindows(&s.mainWindow, s.appWindows), name)
	if err != nil {
		return AppWindow{}, err
	}

	return cloneAppWindow(*appWindow), nil
}

// OpenTab shows a tab in an editor group of an app window, the main one for the name "", and makes
// that editor group the active one. A tab that is open there is shown, and kept where the one asked
// for is no preview. Else a preview takes the place of the editor group's preview, and any other
// tab opens after the active one. A range in the options is sent by EventRangeShown.
func (s *Service) OpenTab(appWindowName string, tab Tab, options OpenTabOptions) error {
	appWindowName = cmp.Or(appWindowName, MainWindowName)

	var groupID int
	err := s.editLayout([]string{appWindowName}, func(appWindows []*AppWindow) error {
		appWindow := appWindows[0]

		editorGroup, err := findTargetGroup(appWindow, options.EditorGroup)
		if err != nil {
			return err
		}
		if options.Beside {
			editorGroup = findGroupBeside(appWindow, editorGroup.ID)
		}

		showTab(editorGroup, tab, editorGroup.ActiveTab+1)
		appWindow.ActiveGroup, groupID = editorGroup.ID, editorGroup.ID

		return nil
	})
	if err != nil || options.Range == nil {
		return err
	}

	s.app.Event.Emit(EventRangeShown, ShownRange{
		AppWindow: appWindowName, EditorGroup: groupID, Path: tab.ID, Range: *options.Range,
	})

	return nil
}

// ShowTab shows the tab at a position of an editor group, and makes that editor group the active
// one.
func (s *Service) ShowTab(appWindowName string, groupID, position int) error {
	return s.editEditorGroup(appWindowName, groupID, func(appWindow *AppWindow, editorGroup *EditorGroup) error {
		if _, err := lookupTab(editorGroup, position); err != nil {
			return err
		}

		editorGroup.ActiveTab, appWindow.ActiveGroup = position, groupID

		return nil
	})
}

// ShowTabView has the tab at a position of an editor group show its file in a view: "" for its
// text, ViewSheet or ViewRichText.
func (s *Service) ShowTabView(appWindowName string, groupID, position int, view TabView) error {
	return s.editEditorGroup(appWindowName, groupID, func(_ *AppWindow, editorGroup *EditorGroup) error {
		if _, err := lookupTab(editorGroup, position); err != nil {
			return err
		}

		editorGroup.Tabs[position].View = view

		return nil
	})
}

// CloseTabs closes the tabs at the positions given of an editor group. An editor group left with
// no tab closes too, but the last one of its app window.
func (s *Service) CloseTabs(appWindowName string, groupID int, positions []int) error {
	return s.editEditorGroup(appWindowName, groupID, func(_ *AppWindow, editorGroup *EditorGroup) error {
		for position := len(editorGroup.Tabs) - 1; position >= 0; position-- {
			if slices.Contains(positions, position) {
				removeTab(editorGroup, position)
			}
		}

		return nil
	})
}

// ListClosingFiles returns the files that the tabs at the positions given of an editor group show
// and no other tab of any app window does, so that closing those tabs leaves each in none. It is
// an error where the app window, the editor group or a tab is not there.
func (s *Service) ListClosingFiles(appWindowName string, groupID int, positions []int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	appWindows := listAppWindows(&s.mainWindow, s.appWindows)
	closingWindow, err := lookupAppWindow(appWindows, appWindowName)
	if err != nil {
		return nil, err
	}
	closing, err := lookupEditorGroup(closingWindow, groupID)
	if err != nil {
		return nil, err
	}

	tabCounts := map[string]int{}
	for _, appWindow := range appWindows {
		for _, editorGroup := range listEditorGroups(appWindow) {
			for _, tab := range editorGroup.Tabs {
				tabCounts[files.FoldPath(findTabFile(tab))]++
			}
		}
	}

	var paths []string
	for _, position := range positions {
		tab, err := lookupTab(closing, position)
		if err != nil {
			return nil, err
		}
		tabCounts[files.FoldPath(findTabFile(tab))]--
		paths = append(paths, findTabFile(tab))
	}

	paths = slices.DeleteFunc(paths, func(path string) bool {
		return path == "" || tabCounts[files.FoldPath(path)] > 0
	})
	slices.Sort(paths)

	return slices.Compact(paths), nil
}

// SplitEditorGroup makes an editor group at a side of another, with a copy of that one's active
// tab, and makes it the active one. It is an error where the editor group holds no tab.
func (s *Service) SplitEditorGroup(appWindowName string, groupID int, side SplitSide) error {
	return s.editEditorGroup(appWindowName, groupID, func(appWindow *AppWindow, editorGroup *EditorGroup) error {
		if len(editorGroup.Tabs) == 0 {
			return fmt.Errorf("editor group %d holds no tab to split with", groupID)
		}

		tab := editorGroup.Tabs[editorGroup.ActiveTab]
		tab.IsPreview = false

		return addEditorGroup(appWindow, groupID, side, tab)
	})
}

// MoveTab moves a tab along its editor group, into another one, or into a new one at a side of one,
// in its app window or in another. The tab is kept, and shows where it lands. Where the editor
// group it goes to has it open already, that one shows and the moved one closes.
func (s *Service) MoveTab(move TabMove) error {
	return s.editLayout([]string{move.AppWindow, move.ToAppWindow}, func(appWindows []*AppWindow) error {
		from, to := appWindows[0], appWindows[1]

		editorGroup, err := lookupEditorGroup(from, move.EditorGroup)
		if err != nil {
			return err
		}
		tab, err := lookupTab(editorGroup, move.Position)
		if err != nil {
			return err
		}

		tab.IsPreview = false

		// A new editor group shifts the others of its row, so the tab leaves its own one first.
		if move.ToSide != "" {
			if _, err := lookupEditorGroup(to, move.ToEditorGroup); err != nil {
				return err
			}

			removeTab(editorGroup, move.Position)

			return addEditorGroup(to, move.ToEditorGroup, move.ToSide, tab)
		}

		target, err := findTargetGroup(to, move.ToEditorGroup)
		if err != nil {
			return err
		}

		position := move.ToPosition
		if from == to && target.ID == move.EditorGroup {
			editorGroup = target
			if position > move.Position {
				position--
			}
		}

		removeTab(editorGroup, move.Position)
		showTab(target, tab, position)
		to.ActiveGroup = target.ID

		return nil
	})
}

// ShowFile opens a tab of a file in the app window that holds Code, unless a tab of some app window
// shows the file already, as a compare with the file at its right does.
func (s *Service) ShowFile(path string) error {
	showsFile := func(tab Tab) bool { return files.IsSamePath(findTabFile(tab), path) }

	s.mu.Lock()
	isShown := false
	for _, appWindow := range listAppWindows(&s.mainWindow, s.appWindows) {
		for _, editorGroup := range listEditorGroups(appWindow) {
			isShown = isShown || slices.ContainsFunc(editorGroup.Tabs, showsFile)
		}
	}
	s.mu.Unlock()

	if isShown {
		return nil
	}

	return s.OpenTab(s.FindPageHolder(CodePage), Tab{TabType: TabFile, ID: path}, OpenTabOptions{})
}

// FollowFiles has the tabs of files that were moved or deleted follow them, in every app window.
// moved maps the path of a file or of a folder to where it is now, and to "" where it is gone. A
// tab of a gone file closes, a compare of it too, and so does a tab that comes to show what
// another tab of its editor group does.
func (s *Service) FollowFiles(moved map[string]string) error {
	return s.editLayout(nil, func(appWindows []*AppWindow) error {
		for _, appWindow := range appWindows {
			for _, editorGroup := range listEditorGroups(appWindow) {
				for position := len(editorGroup.Tabs) - 1; position >= 0; position-- {
					followed, isOpen := followTab(editorGroup.Tabs[position], moved)
					isSame := func(other Tab) bool { return showsSame(other, followed) }
					if !isOpen || slices.ContainsFunc(editorGroup.Tabs[position+1:], isSame) {
						removeTab(editorGroup, position)

						continue
					}

					editorGroup.Tabs[position] = followed
				}
			}
		}

		return nil
	})
}

// readLayout returns the layout a file keeps, without the tabs of files that are gone, and with no
// tab where files are not opened again. A layout that cannot be read is logged and starts anew.
func (s *Service) readLayout(path string, reopensFiles bool) workspaceLayout {
	var kept workspaceLayout
	if err := files.ReadJSON(path, &kept); err != nil {
		s.app.Logger.Error("read the workspace's layout, which starts anew", "error", err)
		kept = workspaceLayout{}
	}

	isGone := func(tab Tab) bool {
		return !reopensFiles || slices.ContainsFunc(listTabSides(tab), func(side CompareSide) bool {
			return !files.IsFile(side.Path)
		})
	}

	kept.MainWindow.Name = MainWindowName
	for _, appWindow := range listAppWindows(&kept.MainWindow, kept.AppWindows) {
		for _, editorGroup := range listEditorGroups(appWindow) {
			editorGroup.Tabs = slices.DeleteFunc(editorGroup.Tabs, isGone)
		}

		trimEditorGroups(appWindow)
	}

	return kept
}

// editLayout changes copies of the app windows with the names given, or of every one for no names,
// then closes their empty editor groups, puts the copies in place of the app windows, keeps the
// layout and sends EventLayoutChanged for each. Nothing changes where the edit fails.
func (s *Service) editLayout(names []string, edit func(appWindows []*AppWindow) error) error {
	s.mu.Lock()

	mainWindow, appWindows := cloneAppWindow(s.mainWindow), cloneAppWindows(s.appWindows)
	edited := listAppWindows(&mainWindow, appWindows)
	if names != nil {
		all := edited
		edited = nil
		for _, name := range names {
			appWindow, err := lookupAppWindow(all, name)
			if err != nil {
				s.mu.Unlock()

				return err
			}

			edited = append(edited, appWindow)
		}
	}

	if err := edit(edited); err != nil {
		s.mu.Unlock()

		return err
	}

	var changed []string
	for _, appWindow := range edited {
		trimEditorGroups(appWindow)
		if !slices.Contains(changed, appWindow.Name) {
			changed = append(changed, appWindow.Name)
		}
	}
	s.mainWindow, s.appWindows = mainWindow, appWindows
	s.mu.Unlock()

	for _, name := range changed {
		s.app.Event.Emit(EventLayoutChanged, name)
	}

	return s.writeLayout()
}

// editEditorGroup changes an editor group of an app window, as editLayout changes the app window.
func (s *Service) editEditorGroup(
	appWindowName string, groupID int, edit func(appWindow *AppWindow, editorGroup *EditorGroup) error,
) error {
	return s.editLayout([]string{appWindowName}, func(appWindows []*AppWindow) error {
		editorGroup, err := lookupEditorGroup(appWindows[0], groupID)
		if err != nil {
			return err
		}

		return edit(appWindows[0], editorGroup)
	})
}

// writeLayout keeps what is open for the workspace whose layout is open. One runs at a time, so
// that the file ends as the last change left the layout.
func (s *Service) writeLayout() error {
	s.layoutWriting.Lock()
	defer s.layoutWriting.Unlock()

	s.mu.Lock()
	path := s.layoutPath
	kept := workspaceLayout{MainWindow: cloneAppWindow(s.mainWindow), AppWindows: cloneAppWindows(s.appWindows)}
	s.mu.Unlock()

	if path == "" {
		return nil
	}

	return files.WriteJSON(path, kept)
}

// listAppWindows returns the main window and the app windows beside it, the main one first.
func listAppWindows(mainWindow *AppWindow, appWindows []AppWindow) []*AppWindow {
	listed := []*AppWindow{mainWindow}
	for position := range appWindows {
		listed = append(listed, &appWindows[position])
	}

	return listed
}

// lookupAppWindow returns the app window of a name among those listAppWindows lists, the main one
// for "".
func lookupAppWindow(appWindows []*AppWindow, name string) (*AppWindow, error) {
	if name == "" || name == MainWindowName {
		return appWindows[0], nil
	}

	for _, appWindow := range appWindows {
		if appWindow.Name == name {
			return appWindow, nil
		}
	}

	return nil, fmt.Errorf("no app window named %q is open", name)
}

// followTab returns a tab with its files where FollowFiles's moved puts them, and false where one
// of them is gone.
func followTab(tab Tab, moved map[string]string) (Tab, bool) {
	sides := listTabSides(tab)
	for position, side := range sides {
		for path, newPath := range moved {
			switch {
			case !files.IsWithin(path, side.Path):
			case newPath == "":
				return tab, false
			default:
				sides[position].Path = files.ToMovedPath(side.Path, path, newPath)
			}
		}
	}

	return withTabSides(tab, sides), true
}

// listTabSides returns the files a tab shows, each as a side: a file tab's own, and the two of a
// compare. A tab of another type shows none.
func listTabSides(tab Tab) []CompareSide {
	switch tab.TabType {
	case TabFile:
		return []CompareSide{{Path: tab.ID}}

	case TabCompare:
		return slices.Clone(tab.Sides)
	}

	return nil
}

// findTabFile returns the file a tab shows as its editor's, which is a compare's right side, and ""
// for a tab of another type.
func findTabFile(tab Tab) string {
	sides := listTabSides(tab)
	if len(sides) == 0 {
		return ""
	}

	return sides[len(sides)-1].Path
}

// withTabSides returns a tab that shows other files, given as listTabSides gives a tab's own.
func withTabSides(tab Tab, sides []CompareSide) Tab {
	switch tab.TabType {
	case TabFile:
		tab.ID = sides[0].Path
	case TabCompare:
		tab.Sides = sides
	}

	return tab
}

// showsSame reports whether two tabs show the same.
func showsSame(tab, other Tab) bool {
	isSame := tab.TabType == other.TabType && tab.ID == other.ID && tab.Origin == other.Origin

	return isSame && slices.Equal(tab.Sides, other.Sides)
}

// findTargetGroup returns the editor group of an id, and for 0 the active one, which is made where
// the app window has none.
func findTargetGroup(appWindow *AppWindow, id int) (*EditorGroup, error) {
	if id != 0 {
		return lookupEditorGroup(appWindow, id)
	}

	if editorGroup, err := lookupEditorGroup(appWindow, appWindow.ActiveGroup); err == nil {
		return editorGroup, nil
	}
	if len(appWindow.EditorGroups) == 0 {
		appWindow.EditorGroups = [][]EditorGroup{{{ID: 1}}}
	}

	return &appWindow.EditorGroups[0][0], nil
}

// findGroupBeside returns the editor group at the right of one, which is made where there is none.
func findGroupBeside(appWindow *AppWindow, id int) *EditorGroup {
	rowPosition, column, _ := locateEditorGroup(appWindow, id)
	groupRow := appWindow.EditorGroups[rowPosition]
	if column+1 == len(groupRow) {
		groupRow = append(groupRow, EditorGroup{ID: nextGroupID(appWindow)})
		appWindow.EditorGroups[rowPosition] = groupRow
	}

	return &groupRow[column+1]
}

// addEditorGroup makes an editor group with one tab at a side of another, as the active one.
func addEditorGroup(appWindow *AppWindow, id int, side SplitSide, tab Tab) error {
	rowPosition, column, _ := locateEditorGroup(appWindow, id)
	added := EditorGroup{ID: nextGroupID(appWindow), Tabs: []Tab{tab}}

	groupRows := appWindow.EditorGroups
	switch side {
	case SideLeft:
		groupRows[rowPosition] = slices.Insert(groupRows[rowPosition], column, added)
	case SideRight:
		groupRows[rowPosition] = slices.Insert(groupRows[rowPosition], column+1, added)
	case SideTop:
		groupRows = slices.Insert(groupRows, rowPosition, []EditorGroup{added})
	case SideBottom:
		groupRows = slices.Insert(groupRows, rowPosition+1, []EditorGroup{added})
	default:
		return fmt.Errorf("an editor group has no side %q", side)
	}

	appWindow.EditorGroups, appWindow.ActiveGroup = groupRows, added.ID

	return nil
}

func lookupEditorGroup(appWindow *AppWindow, id int) (*EditorGroup, error) {
	rowPosition, column, ok := locateEditorGroup(appWindow, id)
	if !ok {
		return nil, fmt.Errorf("%s has no editor group %d", appWindow.Name, id)
	}

	return &appWindow.EditorGroups[rowPosition][column], nil
}

func lookupTab(editorGroup *EditorGroup, position int) (Tab, error) {
	if position < 0 || position >= len(editorGroup.Tabs) {
		return Tab{}, fmt.Errorf("editor group %d has no tab at %d", editorGroup.ID, position)
	}

	return editorGroup.Tabs[position], nil
}

func locateEditorGroup(appWindow *AppWindow, id int) (rowPosition, column int, ok bool) {
	for rowPosition, groupRow := range appWindow.EditorGroups {
		for column, editorGroup := range groupRow {
			if editorGroup.ID == id {
				return rowPosition, column, true
			}
		}
	}

	return 0, 0, false
}

func nextGroupID(appWindow *AppWindow) int {
	id := 0
	for _, editorGroup := range listEditorGroups(appWindow) {
		id = max(id, editorGroup.ID)
	}

	return id + 1
}

// listEditorGroups returns the editor groups of an app window, row by row.
func listEditorGroups(appWindow *AppWindow) []*EditorGroup {
	var editorGroups []*EditorGroup
	for _, groupRow := range appWindow.EditorGroups {
		for column := range groupRow {
			editorGroups = append(editorGroups, &groupRow[column])
		}
	}

	return editorGroups
}

// showTab makes a tab the active one of an editor group. One that is open there stays where it is,
// and is kept where the tab given is no preview. Else a preview takes the place of the editor
// group's preview, and any other tab goes to the position given.
func showTab(editorGroup *EditorGroup, tab Tab, position int) {
	isSame := func(other Tab) bool { return showsSame(other, tab) }
	if open := slices.IndexFunc(editorGroup.Tabs, isSame); open >= 0 {
		editorGroup.Tabs[open].IsPreview = editorGroup.Tabs[open].IsPreview && tab.IsPreview
		editorGroup.ActiveTab = open

		return
	}

	preview := slices.IndexFunc(editorGroup.Tabs, func(other Tab) bool { return other.IsPreview })
	if tab.IsPreview && preview >= 0 {
		editorGroup.Tabs[preview] = tab
		editorGroup.ActiveTab = preview

		return
	}

	position = min(max(position, 0), len(editorGroup.Tabs))
	editorGroup.Tabs = slices.Insert(editorGroup.Tabs, position, tab)
	editorGroup.ActiveTab = position
}

// removeTab takes the tab at a position out of an editor group, whose active tab stays the same
// one where it is another, and else becomes the one after it.
func removeTab(editorGroup *EditorGroup, position int) {
	editorGroup.Tabs = slices.Delete(editorGroup.Tabs, position, position+1)
	if position < editorGroup.ActiveTab {
		editorGroup.ActiveTab--
	}
}

// trimEditorGroups closes the editor groups of an app window that hold no tab, but its last one,
// and has its active editor group and each active tab be one that is there.
func trimEditorGroups(appWindow *AppWindow) {
	count := 0
	for _, groupRow := range appWindow.EditorGroups {
		count += len(groupRow)
	}

	var groupRows [][]EditorGroup
	for _, groupRow := range appWindow.EditorGroups {
		groupRow = slices.DeleteFunc(groupRow, func(editorGroup EditorGroup) bool {
			if len(editorGroup.Tabs) > 0 || count == 1 {
				return false
			}

			count--

			return true
		})
		for column := range groupRow {
			groupRow[column].ActiveTab = max(min(groupRow[column].ActiveTab, len(groupRow[column].Tabs)-1), 0)
		}

		if len(groupRow) > 0 {
			groupRows = append(groupRows, groupRow)
		}
	}

	appWindow.EditorGroups = groupRows
	if _, _, ok := locateEditorGroup(appWindow, appWindow.ActiveGroup); !ok && len(groupRows) > 0 {
		appWindow.ActiveGroup = groupRows[0][0].ID
	}
}

// cloneAppWindow returns an app window that shares no editor group with the one given.
func cloneAppWindow(appWindow AppWindow) AppWindow {
	var groupRows [][]EditorGroup
	for _, groupRow := range appWindow.EditorGroups {
		groupRow = slices.Clone(groupRow)
		for column := range groupRow {
			groupRow[column].Tabs = slices.Clone(groupRow[column].Tabs)
		}

		groupRows = append(groupRows, groupRow)
	}
	appWindow.EditorGroups = groupRows

	return appWindow
}

// cloneAppWindows returns app windows that share no editor group with the ones given.
func cloneAppWindows(appWindows []AppWindow) []AppWindow {
	var cloned []AppWindow
	for _, appWindow := range appWindows {
		cloned = append(cloned, cloneAppWindow(appWindow))
	}

	return cloned
}
