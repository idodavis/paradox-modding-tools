package agent

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// FileState describes how a coding agent handles an instruction file or skill folder.
type FileState string

// FileState values.
const (
	// StateLoaded marks an instruction file or skill folder the agent loads automatically.
	StateLoaded FileState = "loaded"

	// StateAsked marks an instruction file PMT names in session instructions for the agent to read.
	StateAsked FileState = "asked"

	// StateUnseen marks an instruction file or skill folder that never reaches the agent.
	StateUnseen FileState = ""
)

const sharedSkillsFolder = ".agents/skills"

// File describes one instruction file or skill folder in the user's home, the agent folder or a
// workspace mod.
type File struct {
	Place   workspace.Place `json:"place"`
	Skills  []string        `json:"skills"`
	Warning string          `json:"warning"`

	// States maps each chat agent's id to how it handles this file or folder.
	States map[string]FileState `json:"states"`

	// Target is the destination path moving the file or skill folder would place it at, or "" when
	// no move applies.
	Target string `json:"target"`
}

// ListAgentFiles returns the instruction files and skill folders of each chat agent's home path,
// the open workspace's agent folder and each unbroken workspace mod in load order.
func (s *Service) ListAgentFiles() []File {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil
	}

	var listed []File
	for _, row := range listChatAgents() {
		place := s.Workspace.Locate(app.AgentFiles[row.ID].ResolveHome())
		listed = append(listed, File{
			Place:  place,
			States: map[string]FileState{row.ID: StateLoaded},
		})
	}

	agentFolder := ws.AgentFolder
	listed = append(listed, s.listFolderAgentFiles(agentFolder, agentFolder)...)
	for _, mod := range s.Workspace.ListMods() {
		if !mod.Broken {
			listed = append(listed, s.listFolderAgentFiles(agentFolder, mod.Folder)...)
		}
	}

	return listed
}

func (s *Service) listFolderAgentFiles(agentFolder, dir string) []File {
	var listed []File
	for _, rel := range app.ListAgentFiles() {
		switch path := files.Join(dir, rel); {
		case files.IsFile(path):
			listed = append(listed, s.describeAgentFile(agentFolder, path))

		case files.IsFolder(path):
			if folder := s.describeSkillFolder(path); len(folder.Skills) > 0 {
				listed = append(listed, folder)
			}
		}
	}

	return listed
}

func (s *Service) describeAgentFile(agentFolder, path string) File {
	file := File{Place: s.Workspace.Locate(path), States: buildUnseenStates()}
	if file.Place.ReadOnly {
		return file
	}

	rel := file.Place.RelativePath
	for _, row := range listChatAgents() {
		groups, _ := pickLoads(app.AgentFiles[row.ID], file.Place)
		switch first := findFirstPresent(file.Place.Root, groups, rel); first {
		case rel:
			file.States[row.ID] = StateLoaded

		case "":
			file.States[row.ID] = StateAsked

		default:
			file.States[row.ID] = StateAsked
			file.Warning = fmt.Sprintf(
				"%s loads only %s here, so PMT asks it to read %s.", row.Name, first, rel,
			)
		}
	}

	if file.Place.Origin != workspace.OriginAgentFolder {
		file.Target = files.Join(agentFolder, rel)
	}

	return file
}

func findFirstPresent(dir string, groups [][]string, rel string) string {
	for _, group := range groups {
		if !slices.Contains(group, rel) {
			continue
		}

		for _, file := range group {
			if files.IsFile(files.Join(dir, file)) {
				return file
			}
		}
	}

	return ""
}

func (s *Service) describeSkillFolder(path string) File {
	file := File{Place: s.Workspace.Locate(path), States: buildUnseenStates()}
	children, _ := os.ReadDir(path)
	for _, child := range children {
		if child.IsDir() {
			file.Skills = append(file.Skills, child.Name())
		}
	}

	if file.Place.ReadOnly {
		return file
	}

	missed := false
	for _, row := range listChatAgents() {
		_, folders := pickLoads(app.AgentFiles[row.ID], file.Place)
		if slices.Contains(folders, file.Place.RelativePath) {
			file.States[row.ID] = StateLoaded
		} else {
			missed = true
		}
	}

	if !missed {
		return file
	}

	file.Warning = fmt.Sprintf(
		"Not every agent loads skills from here. Every agent loads %s.", sharedSkillsFolder,
	)
	if shared := files.Join(file.Place.Root, sharedSkillsFolder); !files.IsFolder(shared) {
		file.Target = shared
	}

	return file
}

func describeAskedAgentFiles(listed []File, id string) string {
	var paths []string
	for _, file := range listed {
		if file.States[id] == StateAsked {
			paths = append(paths, "- "+file.Place.Path)
		}
	}

	if len(paths) == 0 {
		return ""
	}

	return "The user keeps instructions in the workspace's folders. Before you work in one of " +
		"these folders, read its instruction file below and follow it.\n" +
		strings.Join(paths, "\n")
}

func pickLoads(loads app.Loads, place workspace.Place) ([][]string, []string) {
	switch {
	case place.ReadOnly:
		return nil, nil

	case place.Origin == workspace.OriginAgentFolder:
		return loads.StartFiles, loads.StartSkills
	}

	return loads.ModFiles, loads.ModSkills
}

func listChatAgents() []app.Agent {
	return slices.DeleteFunc(slices.Clone(offeredAgents), func(row app.Agent) bool {
		return row.Completion
	})
}

func buildUnseenStates() map[string]FileState {
	states := make(map[string]FileState)
	for _, row := range listChatAgents() {
		states[row.ID] = StateUnseen
	}

	return states
}

func listSkillFolders(dirs []string) []string {
	var folders []string
	for _, dir := range dirs {
		if skills := files.Join(dir, sharedSkillsFolder); files.IsFolder(skills) {
			folders = append(folders, skills)
		}
	}

	return folders
}
