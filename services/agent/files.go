// files.go lists the files the open workspace's agents follow: instruction
// files and skill folders, and what each agent does with each.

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

// State is what an agent does with a file.
type State string

const (
	// StateLoaded is a file the agent loads by itself.
	StateLoaded State = "loaded"

	// StateAsked is a file the agent does not load, which PMT names in its
	// sessions for it to read.
	StateAsked State = "asked"

	// StateUnseen is a file that never reaches the agent.
	StateUnseen State = ""
)

// File is one instruction file or skill folder that the workspace's agents
// may follow.
type File struct {
	Place   workspace.Place `json:"place"`
	Skills  []string        `json:"skills"`
	Warning string          `json:"warning"`

	// States holds each agent's state by its id. An agent the file is not
	// for, such as another agent's home file, has none.
	States map[string]State `json:"states"`

	// Target is where a move would put the file, "" for none: a mod's
	// instruction file goes into the agent folder, and a skill folder some
	// agent misses goes into .agents/skills when that is not there yet.
	Target string `json:"target"`
}

// ListFiles returns the files the open workspace's agents follow: each
// agent's own file in the user's home, made or not, then the agent folder's,
// then each mod's in load order. An external mod's files are listed, but no
// agent follows them. It returns none while no workspace is open.
func (s *Service) ListFiles() []File {
	ws, err := s.Workspace.Session()
	if err != nil {
		return nil
	}

	var listed []File
	for _, row := range listChats() {
		place := s.Workspace.Locate(app.AgentFiles[row.ID].ResolveHome())
		listed = append(listed, File{Place: place, States: map[string]State{row.ID: StateLoaded}})
	}

	folder := *ws.AgentFolder.Load()
	listed = append(listed, s.listFolder(folder, folder)...)
	for _, mod := range s.Workspace.ListMods() {
		if !mod.Broken {
			listed = append(listed, s.listFolder(folder, mod.Dir)...)
		}
	}

	return listed
}

// listFolder returns the instruction files and skill folders in a folder, and
// what each agent does with each there. Of the paths an agent loads, a file
// is an instruction file and a folder a skill folder, listed once it holds a
// skill.
func (s *Service) listFolder(agentFolder, dir string) []File {
	var listed []File
	for _, rel := range app.ListAgentFiles() {
		switch path := files.Join(dir, rel); {
		case files.IsFile(path):
			listed = append(listed, s.describeFile(agentFolder, path))

		case files.IsFolder(path):
			if folder := s.describeSkills(path); len(folder.Skills) > 0 {
				listed = append(listed, folder)
			}
		}
	}

	return listed
}

// describeFile returns an instruction file. An agent loads the first file
// present of the group that holds it; any other agent, and one whose group
// has another file first, is asked to read it.
func (s *Service) describeFile(agentFolder, path string) File {
	file := File{Place: s.Workspace.Locate(path), States: buildStates()}
	if file.Place.ReadOnly {
		return file
	}

	for _, row := range listChats() {
		groups, _ := pickLoads(app.AgentFiles[row.ID], file.Place)
		switch first := findFirst(file.Place.Root, groups, file.Place.Rel); first {
		case file.Place.Rel:
			file.States[row.ID] = StateLoaded

		case "":
			file.States[row.ID] = StateAsked

		default:
			file.States[row.ID] = StateAsked
			file.Warning = fmt.Sprintf("%s loads only %s here, so PMT asks it to read %s.", row.Name, first, file.Place.Rel)
		}
	}

	if file.Place.Origin != workspace.OriginAgentFolder {
		file.Target = files.Join(agentFolder, file.Place.Rel)
	}

	return file
}

// findFirst returns the first file present in a folder of the group of
// instruction files that holds the given one, "" where no group holds it.
func findFirst(dir string, groups [][]string, rel string) string {
	for _, group := range groups {
		if !slices.Contains(group, rel) {
			continue
		}

		for _, candidate := range group {
			if files.IsFile(files.Join(dir, candidate)) {
				return candidate
			}
		}
	}

	return ""
}

// describeSkills returns a skill folder, with its skills. An agent that does
// not load it there never sees it.
func (s *Service) describeSkills(path string) File {
	file := File{Place: s.Workspace.Locate(path), States: buildStates()}
	skills, _ := os.ReadDir(path)
	for _, skill := range skills {
		if skill.IsDir() {
			file.Skills = append(file.Skills, skill.Name())
		}
	}

	if file.Place.ReadOnly {
		return file
	}

	missed := false
	for _, row := range listChats() {
		_, folders := pickLoads(app.AgentFiles[row.ID], file.Place)
		if slices.Contains(folders, file.Place.Rel) {
			file.States[row.ID] = StateLoaded
		} else {
			missed = true
		}
	}

	if !missed {
		return file
	}

	file.Warning = fmt.Sprintf("Not every agent loads skills from here. Every agent loads %s.", sharedSkills)
	if shared := files.Join(file.Place.Root, sharedSkills); !files.IsFolder(shared) {
		file.Target = shared
	}

	return file
}

// sharedSkills is the skill folder every agent loads, in the agent folder and
// in a mod's.
const sharedSkills = ".agents/skills"

// describeAsked returns the text that names the instruction files an agent
// is asked to read, "" for none. Measured with Claude and Codex: each read
// such a file before working in its folder, and followed it.
func describeAsked(listed []File, id string) string {
	var paths []string
	for _, file := range listed {
		if file.States[id] == StateAsked {
			paths = append(paths, "- "+file.Place.Path)
		}
	}

	if len(paths) == 0 {
		return ""
	}

	return "The user keeps instructions in the workspace's folders. Before you work in one of these folders, " +
		"read its instruction file below and follow it.\n" + strings.Join(paths, "\n")
}

// pickLoads returns the groups of instruction files and the skill folders an
// agent loads by itself in the folder of a file: those of the folder it
// starts in for the agent folder, a mod's for a mod, and none for an external
// mod.
func pickLoads(loads app.Loads, place workspace.Place) ([][]string, []string) {
	switch {
	case place.ReadOnly:
		return nil, nil
	case place.Origin == workspace.OriginAgentFolder:
		return loads.StartFiles, loads.StartSkills
	}

	return loads.ModFiles, loads.ModSkills
}

// listChats returns the rows of the agents PMT offers for a chat.
func listChats() []app.Agent {
	return slices.DeleteFunc(slices.Clone(agents), func(row app.Agent) bool { return row.Completion })
}

// buildStates returns the states of a file no agent is known to follow yet:
// unseen by each agent PMT offers for a chat.
func buildStates() map[string]State {
	states := map[string]State{}
	for _, row := range listChats() {
		states[row.ID] = StateUnseen
	}

	return states
}

// listSkillFolders returns the .agents/skills folders of the given folders
// that are on disk.
func listSkillFolders(dirs []string) []string {
	var folders []string
	for _, dir := range dirs {
		if skills := files.Join(dir, sharedSkills); files.IsFolder(skills) {
			folders = append(folders, skills)
		}
	}

	return folders
}
