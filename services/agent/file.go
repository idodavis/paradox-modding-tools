package agent

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/workspace"
)

// A FileReading is what an agent does with a file that instructs agents.
type FileReading string

const (
	// ReadingLoaded is a file the agent loads by itself.
	ReadingLoaded FileReading = "loaded"

	// ReadingAsked is a file it does not load, which each of its sessions is asked to read.
	ReadingAsked FileReading = "asked"

	// ReadingNone is a file that never reaches it.
	ReadingNone FileReading = "none"
)

// An AgentFile is an instruction file or a folder of skills that the agents of a workspace follow.
type AgentFile struct {
	Place workspace.Place `json:"place"`

	// IsMissing is whether it is an agent's own file at home that nobody has made yet.
	IsMissing bool `json:"isMissing"`

	// Skills are the names of the skills in a folder of them.
	Skills []string `json:"skills"`

	// Readings say what each agent does with it, by the agent's id. An agent it is not meant for,
	// as another's own file at home, has none.
	Readings map[string]FileReading `json:"readings"`

	// Warning is what the user may not expect of the Readings, and "" for nothing.
	Warning string `json:"warning"`

	// MovePath is where MoveAgentFile would put it for more agents or mods to follow it, and ""
	// where it is best left.
	MovePath string `json:"movePath"`
}

// sharedSkills is the folder of skills that every agent loads, in the agent folder and in a mod.
const sharedSkills = ".agents/skills"

// ListAgentFiles returns the files the agents of the open workspace follow: each agent's own at
// home, whether or not it is there, then the agent folder's, and then each mod's in load order.
// Those of an external mod are listed, and no agent follows them. There are none while no workspace
// is open.
func (s *Service) ListAgentFiles() []AgentFile {
	open := s.workspace.FindOpenWorkspace()
	if open == nil {
		return nil
	}

	var listed []AgentFile
	for position, homePath := range ListHomePaths() {
		agent := listSessionAgents()[position]
		file := AgentFile{
			Place: s.findPlace(homePath), IsMissing: !files.IsFile(homePath),
			Readings: map[string]FileReading{agent.ID: ReadingLoaded},
		}
		if agent.isHomeFileAsked {
			file.Readings[agent.ID] = ReadingAsked
		}
		listed = append(listed, file)
	}

	folders := []string{open.AgentFolder}
	for _, mod := range open.Mods {
		if !mod.IsMissing {
			folders = append(folders, mod.Folder)
		}
	}
	for _, folder := range folders {
		for _, relativePath := range listInstructing(folder) {
			if file := s.describeAgentFile(open, folder, relativePath); file.Skills != nil || !file.Place.IsFolder {
				listed = append(listed, file)
			}
		}
	}

	return listed
}

// findPlace returns the place of a path, which has the path alone where no workspace is open.
func (s *Service) findPlace(path string) workspace.Place {
	place, err := s.workspace.FindPlace(path)
	if err != nil {
		place.Path = path
	}

	return place
}

// listInstructing returns the relative path of each file and each folder of skills in a folder that
// some agent loads, in the agent folder or in a mod.
func listInstructing(folder string) []string {
	var relativePaths []string
	for _, agent := range listSessionAgents() {
		for _, loaded := range []loads{agent.inAgentFolder, agent.inMods} {
			for _, name := range append(slices.Concat(loaded.files...), loaded.skills...) {
				relativePaths = append(relativePaths, listMatches(folder, name)...)
			}
		}
	}

	slices.Sort(relativePaths)

	return slices.Compact(relativePaths)
}

// listMatches returns the relative paths on disk in a folder that a name stands for, which may hold
// a * for the name of any file.
func listMatches(folder, name string) []string {
	// The only error is of a name written wrong, and none of those in offeredAgents is.
	matches, _ := fs.Glob(os.DirFS(folder), name)

	return matches
}

// describeAgentFile returns an instruction file or a folder of skills, by its relative path in the
// agent folder or in a mod's.
func (s *Service) describeAgentFile(open *workspace.OpenWorkspace, folder, relativePath string) AgentFile {
	file := AgentFile{Place: s.findPlace(files.Join(folder, relativePath)), Readings: map[string]FileReading{}}
	if file.Place.IsFolder {
		file.Skills = listSkills(file.Place.Path)
	}

	isInAgentFolder := folder == open.AgentFolder
	for _, agent := range listSessionAgents() {
		loaded := agent.inMods
		if isInAgentFolder {
			loaded = agent.inAgentFolder
		}

		switch {
		case file.Place.ReadOnlyReason != "":
			file.Readings[agent.ID] = ReadingNone

		case file.Place.IsFolder:
			file.Readings[agent.ID] = ReadingLoaded
			if !slices.Contains(loaded.skills, relativePath) {
				file.Readings[agent.ID] = ReadingNone
				file.Warning = "Not every agent loads skills from here. Every agent loads " + sharedSkills + "."
			}

		default:
			file.Readings[agent.ID] = ReadingAsked
			switch first := loaded.findFirst(folder, relativePath); first {
			case relativePath:
				file.Readings[agent.ID] = ReadingLoaded
			case "":
			default:
				file.Warning = fmt.Sprintf("%s loads only %s here, so PMT asks it to read %s.", agent.Name, first, relativePath)
			}
		}
	}

	shared := files.Join(folder, sharedSkills)
	switch {
	case file.Place.ReadOnlyReason != "":
	case file.Place.IsFolder && file.Warning != "" && !files.IsFolder(shared):
		file.MovePath = shared
	case !file.Place.IsFolder && !isInAgentFolder:
		file.MovePath = files.Join(open.AgentFolder, relativePath)
	}

	return file
}

// listSkills returns the names of the skills in a folder of them.
func listSkills(folder string) []string {
	var names []string
	for _, relativePath := range listMatches(folder, "*/SKILL.md") {
		names = append(names, path.Dir(relativePath))
	}

	return names
}

// findFirst returns the file an agent loads of the group that an instruction file is of, and "" for
// a file of no group.
func (l loads) findFirst(folder, relativePath string) string {
	for _, names := range l.files {
		position := slices.IndexFunc(names, func(name string) bool {
			isMatch, _ := path.Match(name, relativePath)

			return isMatch
		})
		if position < 0 {
			continue
		}

		for _, name := range names[:position] {
			if matches := listMatches(folder, name); len(matches) > 0 {
				return matches[0]
			}
		}

		return relativePath
	}

	return ""
}

// describeAskedFiles returns the text that asks an agent to read the instruction files it does not
// load by itself, and "" where there are none.
func describeAskedFiles(listed []AgentFile, agentID string) string {
	const asked = "The user keeps instructions in the workspace's folders. Before you work in one of these " +
		"folders, read its instruction file below and follow it."

	text := ""
	for _, file := range listed {
		if file.Readings[agentID] == ReadingAsked && !file.IsMissing {
			text += "\n- " + file.Place.Path
		}
	}
	if text == "" {
		return ""
	}

	return asked + text
}

// AgentFileOptions say which file CreateAgentFile makes.
type AgentFileOptions struct {
	// Folder is that of a mod, and "" for the agent folder.
	Folder string `json:"folder"`

	// Label is that of one of an agent's NewFiles, and Name what the user calls it. Both are ""
	// for an instruction file, which every agent follows.
	Label string `json:"label"`
	Name  string `json:"name"`
}

// CreateAgentFile makes a file that instructs agents, and returns the edit that undoes it.
func (s *Service) CreateAgentFile(options AgentFileOptions) (loadorder.FileEdit, error) {
	relativePath, text, err := describeNewFile(options)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	if options.Folder == "" {
		if options.Folder, err = s.workspace.CreateAgentFolder(); err != nil {
			return loadorder.FileEdit{}, err
		}
	}

	newText := files.NewText(relativePath, text)

	return s.workspace.ApplyEdit(loadorder.FileEdit{
		Label: "Create " + relativePath,
		Parts: []loadorder.EditPart{{
			Work: loadorder.WorkCreate, Path: files.Join(options.Folder, relativePath), Text: &newText,
		}},
	})
}

// describeNewFile returns the relative path and the text of the file the options ask for.
func describeNewFile(options AgentFileOptions) (relativePath, text string, err error) {
	const instructions = "AGENTS.md"
	if options.Label == "" {
		return instructions, "", nil
	}

	if !regexp.MustCompile(`^[\pL\pN][\pL\pN _-]*$`).MatchString(options.Name) {
		return "", "", fmt.Errorf("the name of a %s holds letters, digits, - and _ alone", options.Label)
	}

	var made *NewAgentFile
	for _, agent := range listSessionAgents() {
		for _, newFile := range agent.NewFiles {
			if made == nil && newFile.Label == options.Label {
				made = &newFile
			}
		}
	}
	if made == nil {
		return "", "", fmt.Errorf("no agent reads a file called %q", options.Label)
	}

	if !made.InMods && options.Folder != "" {
		return "", "", fmt.Errorf("no agent reads a %s from a mod", options.Label)
	}

	fill := strings.NewReplacer("%s", options.Name)

	return fill.Replace(made.Path), fill.Replace(made.text), nil
}

// MoveAgentFile moves a file to its MovePath, and returns the edit that undoes it.
func (s *Service) MoveAgentFile(filePath string) (loadorder.FileEdit, error) {
	for _, file := range s.ListAgentFiles() {
		if file.Place.Path == filePath && file.MovePath != "" {
			return s.workspace.ApplyEdit(loadorder.FileEdit{
				Label: "Move " + file.Place.RelativePath,
				Parts: []loadorder.EditPart{{Work: loadorder.WorkMove, Path: filePath, NewPath: file.MovePath}},
			})
		}
	}

	return loadorder.FileEdit{}, fmt.Errorf("%s has no other place that more agents would read", filePath)
}
