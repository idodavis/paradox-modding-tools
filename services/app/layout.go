package app

import (
	"encoding/json"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/files"
)

// Layout is what a workspace has open: the app windows, and the tabs of each part.
type Layout struct {
	// WorkspaceID is "" while no workspace is open.
	WorkspaceID string `json:"workspaceId"`

	// AppWindows are the open ones by name, each with the folded path of its folder, or "". A name
	// is a row of the frontend's table. In "files:<path>" and "editor:<number>" it also says which
	// one it is, and the app window then belongs to the open workspace.
	AppWindows map[string]string `json:"appWindows"`

	// Parts are by the name of the app window each has or would have, as "code".
	Parts map[string]LayoutPart `json:"parts"`

	// Left is Code's part as it was when the workspace was last left. It is empty once Code has
	// shown a file again.
	Left LayoutPart `json:"left"`

	// Places are those of the workspace's own app windows, which open again with it.
	Places map[string]ScreenPlace `json:"places"`
}

// LayoutPart is the editor groups of Code, or of an app window with editors of its own.
type LayoutPart struct {
	// Groups are the editor groups with their tabs and the active one, which the frontend alone
	// reads.
	Groups json.RawMessage `json:"groups"`

	// File is the path of the file shown in it, or "".
	File string `json:"file"`

	// Paths are those of the tabs' files, by folded path.
	Paths map[string]string `json:"paths"`
}

// Layout returns what the workspace whose layout is open has open.
func (s *Service) Layout() Layout {
	s.mu.Lock()
	defer s.mu.Unlock()

	layout := s.layout
	layout.Parts, layout.Places = maps.Clone(layout.Parts), maps.Clone(layout.Places)
	layout.AppWindows = make(map[string]string, len(s.windows))
	for _, window := range s.windows {
		path, isFolder := strings.CutPrefix(window.Name(), "files:")
		if !isFolder {
			path = ""
		}

		layout.AppWindows[window.Name()] = files.FoldPath(path)
	}

	return layout
}

// OpenLayout closes the app windows of the workspace that is left, which keep their parts, and
// opens those of another, with every app window that was open when PMT closed. No workspace is "".
// The failed jobs of the one that is left go, but a release's and an upload's stay.
func (s *Service) OpenLayout(workspaceID string) {
	s.opening.Lock()
	defer s.opening.Unlock()

	s.mu.Lock()
	isOpen := s.layout.WorkspaceID == workspaceID
	left := slices.DeleteFunc(slices.Clone(s.windows), func(window *application.WebviewWindow) bool {
		return !isOfWorkspace(window.Name())
	})
	s.mu.Unlock()
	if isOpen {
		return
	}

	// The other workspace opens after this call, so none of these failures is its own.
	s.Jobs.change(func() {
		s.Jobs.jobs = slices.DeleteFunc(s.Jobs.jobs, func(job *Job) bool {
			return job.Error != "" && job.Kind != JobRelease && job.Kind != JobUpload
		})
	})

	for _, window := range left {
		s.keepPlace(window)
	}

	layout := s.readLayout(workspaceID)
	names := slices.Sorted(maps.Keys(layout.Places))
	for name, place := range s.Config.Config().AppWindows {
		if _, err := s.lookupAppWindow(name); err != nil && place.Open && workspaceID != "" {
			names = append(names, name)
		}
	}

	s.mu.Lock()
	s.layout = layout
	s.windows = slices.DeleteFunc(s.windows, func(window *application.WebviewWindow) bool {
		return slices.Contains(left, window)
	})
	s.mu.Unlock()

	for _, window := range left {
		window.Close()
	}

	for _, name := range names {
		s.openAppWindow(name, "/?window="+url.QueryEscape(name))
	}

	application.Get().Event.Emit(EventLayoutChanged)
}

// SetLayoutPart keeps a part of a workspace's layout as its app window has it now. The others are
// told where its files changed. A part of a workspace that has been left is dropped.
func (s *Service) SetLayoutPart(workspaceID, name string, part LayoutPart) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if workspaceID != s.layout.WorkspaceID {
		return nil
	}

	old := s.layout.Parts[name]
	s.layout.Parts[name] = part
	endsLeft := name == "code" && part.File != "" && s.layout.Left.File != ""
	if endsLeft {
		s.layout.Left = LayoutPart{}
	}

	if endsLeft || part.File != old.File || !maps.Equal(part.Paths, old.Paths) {
		application.Get().Event.Emit(EventLayoutChanged)
	}

	return s.writeLayout()
}

// ResolveLayout returns the file that keeps a workspace's layout.
func ResolveLayout(folders Folders, workspaceID string) string {
	return filepath.Join(folders.Layouts, workspaceID+".json")
}

func (s *Service) readLayout(workspaceID string) Layout {
	// A layout that cannot be read starts anew.
	layout, _ := ReadJSON[Layout](ResolveLayout(s.Config.Folders, workspaceID))
	if code := layout.Parts["code"]; code.File != "" {
		layout.Left = code
	}

	setting, _ := s.Config.LookupSetting(workspaceID, "general.reopenTabs")
	if reopens, _ := strconv.ParseBool(setting); !reopens {
		layout = Layout{Left: layout.Left}
	}

	layout.WorkspaceID = workspaceID
	if layout.Parts == nil {
		layout.Parts, layout.Places = map[string]LayoutPart{}, map[string]ScreenPlace{}
	}

	return layout
}

// writeLayout writes the open layout. The caller holds mu.
func (s *Service) writeLayout() error {
	return WriteJSON(ResolveLayout(s.Config.Folders, s.layout.WorkspaceID), s.layout)
}

// isOfWorkspace reports whether an app window belongs to the open workspace, by its name.
func isOfWorkspace(name string) bool {
	return strings.Contains(name, ":")
}
