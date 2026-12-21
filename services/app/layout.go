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

// A Tab is one tab of an editor group, which shows what its id names among those of its type.
type Tab struct {
	// TabType is the row of the frontend's table of tabs that draws it, and ID what it shows of
	// that type: a file's path for TabFile, and "" for TabCompare, which shows its Sides.
	TabType string `json:"tabType"`
	ID      string `json:"id"`

	// Sides are the two sides of a TabCompare, the left one first.
	Sides []CompareSide `json:"sides"`

	// IsPreview is whether the next tab opened as a preview takes its place.
	IsPreview bool `json:"isPreview"`
}

// The types of the tabs that show files, which follow a file that moves and close with one that
// is gone.
const (
	TabFile    = "file"
	TabCompare = "compare"
)

// A CompareSide is one side of a compare: a file's text as PMT has it open, or as the disk holds
// it.
type CompareSide struct {
	Path     string `json:"path"`
	IsOnDisk bool   `json:"isOnDisk"`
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

	appWindow, err := s.lookupAppWindow(name)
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
	return s.editLayout([]string{appWindowName}, func(appWindows []*AppWindow) error {
		editorGroup, err := lookupEditorGroup(appWindows[0], groupID)
		if err != nil {
			return err
		}
		if _, err := lookupTab(editorGroup, position); err != nil {
			return err
		}

		editorGroup.ActiveTab, appWindows[0].ActiveGroup = position, groupID

		return nil
	})
}

// CloseTabs closes the tabs at the positions given of an editor group. An editor group left with
// no tab closes too, but the last one of its app window.
func (s *Service) CloseTabs(appWindowName string, groupID int, positions []int) error {
	return s.editLayout([]string{appWindowName}, func(appWindows []*AppWindow) error {
		editorGroup, err := lookupEditorGroup(appWindows[0], groupID)
		if err != nil {
			return err
		}

		for position := len(editorGroup.Tabs) - 1; position >= 0; position-- {
			if slices.Contains(positions, position) {
				removeTab(editorGroup, position)
			}
		}

		return nil
	})
}

// SplitEditorGroup makes an editor group at a side of another, with a copy of that one's active
// tab, and makes it the active one. It is an error where the editor group holds no tab.
func (s *Service) SplitEditorGroup(appWindowName string, groupID int, side SplitSide) error {
	return s.editLayout([]string{appWindowName}, func(appWindows []*AppWindow) error {
		editorGroup, err := lookupEditorGroup(appWindows[0], groupID)
		if err != nil {
			return err
		}
		if len(editorGroup.Tabs) == 0 {
			return fmt.Errorf("editor group %d holds no tab to split with", groupID)
		}

		tab := editorGroup.Tabs[editorGroup.ActiveTab]
		tab.IsPreview = false

		return addEditorGroup(appWindows[0], groupID, side, tab)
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

// ShowFile opens a tab of a file in the main window, unless a tab of some app window shows the file
// already, as a compare with the file at its right does.
func (s *Service) ShowFile(path string) error {
	showsFile := func(tab Tab) bool {
		sides := listTabSides(tab)

		return len(sides) > 0 && files.IsSamePath(sides[len(sides)-1].Path, path)
	}

	s.mu.Lock()
	isShown := false
	for _, appWindow := range append([]*AppWindow{&s.mainWindow}, toPointers(s.appWindows)...) {
		for _, editorGroup := range listEditorGroups(appWindow) {
			isShown = isShown || slices.ContainsFunc(editorGroup.Tabs, showsFile)
		}
	}
	s.mu.Unlock()

	if isShown {
		return nil
	}

	return s.OpenTab(MainWindowName, Tab{TabType: TabFile, ID: path}, OpenTabOptions{})
}

// MoveFileTabs has every tab of a file that was moved, or of a file below a folder that was, show
// it where it is now. A tab that then shows what another tab of its editor group does closes.
func (s *Service) MoveFileTabs(path, newPath string) error {
	return s.editFileTabs(func(tab Tab) (Tab, bool) {
		sides := listTabSides(tab)
		for position := range sides {
			sides[position].Path = files.MovePath(sides[position].Path, path, newPath)
		}

		return withTabSides(tab, sides), true
	})
}

// CloseFileTabs closes every tab of a file, or of a file below a folder, in every app window: a
// compare of it too.
func (s *Service) CloseFileTabs(path string) error {
	return s.editFileTabs(func(tab Tab) (Tab, bool) {
		isOfPath := func(side CompareSide) bool { return files.IsWithin(path, side.Path) }

		return tab, !slices.ContainsFunc(listTabSides(tab), isOfPath)
	})
}

// editFileTabs gives every tab of every app window to an edit, which returns the tab as it is to
// be and whether it stays open.
func (s *Service) editFileTabs(edit func(tab Tab) (Tab, bool)) error {
	return s.editLayout(nil, func(appWindows []*AppWindow) error {
		for _, appWindow := range appWindows {
			for _, editorGroup := range listEditorGroups(appWindow) {
				for position := len(editorGroup.Tabs) - 1; position >= 0; position-- {
					edited, isOpen := edit(editorGroup.Tabs[position])
					isSame := func(other Tab) bool { return showsSame(other, edited) }
					if !isOpen || slices.ContainsFunc(editorGroup.Tabs[position+1:], isSame) {
						removeTab(editorGroup, position)

						continue
					}

					editorGroup.Tabs[position] = edited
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
	for _, appWindow := range append([]*AppWindow{&kept.MainWindow}, toPointers(kept.AppWindows)...) {
		for _, editorGroup := range listEditorGroups(appWindow) {
			editorGroup.Tabs = slices.DeleteFunc(editorGroup.Tabs, isGone)
		}

		trimEditorGroups(appWindow)
	}

	return kept
}

// editLayout changes the app windows with the names given, or every one for no names, then closes
// their empty editor groups, keeps the layout and sends EventLayoutChanged for each. Nothing is
// kept or sent where the edit fails.
func (s *Service) editLayout(names []string, edit func(appWindows []*AppWindow) error) error {
	s.mu.Lock()

	appWindows := append([]*AppWindow{&s.mainWindow}, toPointers(s.appWindows)...)
	if names != nil {
		appWindows = appWindows[:0]
		for _, name := range names {
			appWindow, err := s.lookupAppWindow(name)
			if err != nil {
				s.mu.Unlock()

				return err
			}

			appWindows = append(appWindows, appWindow)
		}
	}

	err := edit(appWindows)
	var changed []string
	for _, appWindow := range appWindows {
		trimEditorGroups(appWindow)
		if !slices.Contains(changed, appWindow.Name) {
			changed = append(changed, appWindow.Name)
		}
	}
	s.mu.Unlock()

	if err != nil {
		return err
	}

	for _, name := range changed {
		s.app.Event.Emit(EventLayoutChanged, name)
	}

	return s.writeLayout()
}

// lookupAppWindow returns the app window of a name, the main one for "". The caller holds mu.
func (s *Service) lookupAppWindow(name string) (*AppWindow, error) {
	if name == "" || name == MainWindowName {
		return &s.mainWindow, nil
	}

	for position := range s.appWindows {
		if s.appWindows[position].Name == name {
			return &s.appWindows[position], nil
		}
	}

	return nil, fmt.Errorf("no app window named %q is open", name)
}

// writeLayout keeps what is open for the workspace whose layout is open. One runs at a time, so
// that the file ends as the last change left the layout.
func (s *Service) writeLayout() error {
	s.layoutWriting.Lock()
	defer s.layoutWriting.Unlock()

	s.mu.Lock()
	path := s.layoutPath
	kept := workspaceLayout{MainWindow: cloneAppWindow(s.mainWindow)}
	for _, appWindow := range s.appWindows {
		kept.AppWindows = append(kept.AppWindows, cloneAppWindow(appWindow))
	}
	s.mu.Unlock()

	if path == "" {
		return nil
	}

	return files.WriteJSON(path, kept)
}

// listTabSides returns the files a tab shows, each as a side: a file tab's own, and the two of a
// compare. A tab of another type shows none, and neither does a compare whose id cannot be read.
func listTabSides(tab Tab) []CompareSide {
	switch tab.TabType {
	case TabFile:
		return []CompareSide{{Path: tab.ID}}

	case TabCompare:
		return slices.Clone(tab.Sides)
	}

	return nil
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
	return tab.TabType == other.TabType && tab.ID == other.ID && slices.Equal(tab.Sides, other.Sides)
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

func toPointers(appWindows []AppWindow) []*AppWindow {
	pointers := make([]*AppWindow, len(appWindows))
	for position := range appWindows {
		pointers[position] = &appWindows[position]
	}

	return pointers
}
