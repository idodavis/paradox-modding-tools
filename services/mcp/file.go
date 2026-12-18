package mcp

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/workspace"
)

// A pathRequest names a file or a folder.
type pathRequest struct {
	Path string `json:"path" jsonschema:"its absolute path"`
}

type readRequest struct {
	pathRequest
	Line  int `json:"line,omitempty" jsonschema:"the first line wanted; 1 if left out"`
	Limit int `json:"limit,omitempty" jsonschema:"the most lines wanted; 2000 if left out"`
}

// readFile answers read_file.
func (s *Service) readFile(request readRequest) (string, error) {
	const defaultLimit = 2000

	newest, err := s.readNewest(request.Path, "")
	if err != nil {
		return "", err
	}

	facts := []string{fmt.Sprintf("%s is in %s.", newest.Path, newest.describeOrigin())}
	if newest.ReadOnlyReason != "" {
		facts = append(facts, "It is read only: "+newest.ReadOnlyReason+".")
	}
	if newest.Hiding != nil {
		facts = append(facts, "The game does not read it: "+describeHiding(newest.loadOrder, *newest.Hiding)+".")
	}
	if s.isUnsaved(newest.Path) {
		facts = append(facts, "The user has changes in it that are not saved, and this text has them.")
	}

	lines := strings.Split(strings.ReplaceAll(newest.text.Text, "\r\n", "\n"), "\n")
	first := min(max(request.Line, 1), len(lines))
	limit := request.Limit
	if limit < 1 {
		limit = defaultLimit
	}
	last := min(first-1+limit, len(lines))
	if last-first+1 < len(lines) {
		facts = append(facts, fmt.Sprintf("These are lines %d to %d of %d.", first, last, len(lines)))
	}

	return strings.Join(facts, " ") + "\n\n" + strings.Join(lines[first-1:last], "\n"), nil
}

type judgeRequest struct {
	pathRequest
	Text  string `json:"text,omitempty" jsonschema:"a text to judge in place of the file's own; leave it out for the file as it is"`
	Limit int    `json:"limit,omitempty" jsonschema:"the most problems wanted; 50 if left out"`
}

// judgeFile answers judge_file.
func (s *Service) judgeFile(request judgeRequest) (string, error) {
	newest, err := s.readNewest(request.Path, request.Text)
	if err != nil {
		return "", err
	}
	if _, isMod := newest.loadOrder.FindMod(newest.Origin); !isMod {
		return "", fmt.Errorf("PMT judges the files of mods, and %s is in %s", newest.Path, newest.describeOrigin())
	}

	var lines []string
	for _, finding := range newest.loadOrder.JudgeFile(newest.Path) {
		line := newest.loadOrder.Schema.Checks[finding.Check].Severity + ", " + describeFinding(finding, newest.Path)
		if _, ok := newest.loadOrder.FindFix(finding); ok {
			line += " PMT has a fix for it, by apply_fix."
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return fmt.Sprintf("PMT's checks find nothing wrong in %s.", newest.Path), nil
	}

	return joinLines(lines, resolveLimit(request.Limit)), nil
}

// describeFinding returns a finding in a line: where it is, its check and its sentence. A site in
// the file at the given path is told by its line alone.
func describeFinding(finding document.Finding, path string) string {
	var places []string
	for _, site := range finding.Sites {
		if site.Path == path {
			places = append(places, fmt.Sprintf("line %d", site.Range.StartLine))
		} else {
			places = append(places, describeSite(site))
		}
	}

	return fmt.Sprintf("%s (%s): %s", strings.Join(places, ", "), finding.Check, document.JoinSentence(finding.Sentence))
}

func describeSite(site document.Site) string {
	return fmt.Sprintf("%s:%d:%d", site.Path, site.Range.StartLine, site.Range.StartColumn)
}

// listFolder answers list_folder.
func (s *Service) listFolder(request pathRequest) (string, error) {
	_, place, err := s.findPlace(request.Path)
	if err != nil {
		return "", err
	}

	places, err := s.workspace.ListFolder(place.Path, workspace.FolderOptions{})
	if err != nil {
		return "", err
	}
	if len(places) == 0 {
		return place.Path + " is empty.", nil
	}

	names := make([]string, len(places))
	for position, child := range places {
		names[position] = filepath.Base(child.Path)
		if child.IsFolder {
			names[position] += "/"
		}
	}

	return strings.Join(names, "\n"), nil
}

type findRequest struct {
	Query string `json:"query" jsonschema:"the words to search for"`
	Limit int    `json:"limit,omitempty" jsonschema:"the most answers wanted; 50 if left out"`
}

// findFiles answers find_files.
func (s *Service) findFiles(request findRequest) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	mounts := open.LoadOrder.Mounts
	listed := func(yield func(files.File) bool) {
		for position, file := range mounts.Files {
			if mounts.IsListed(int32(position)) && !yield(file) {
				return
			}
		}
	}
	listTexts := func(file files.File) []string { return []string{file.RelativePath} }

	hits := match.List(match.ParseSearch(request.Query), listed, listTexts, nil, len(mounts.Files))
	if len(hits) == 0 {
		return "", fmt.Errorf("no file of the mods or the game fits %q; list_folder lists a folder", request.Query)
	}

	paths := make([]string, len(hits))
	for position, hit := range hits {
		paths[position] = hit.Choice.Path
	}

	return joinLines(paths, resolveLimit(request.Limit)), nil
}

// listCopies answers list_copies.
func (s *Service) listCopies(request pathRequest) (string, error) {
	open, place, err := s.findPlace(request.Path)
	if err != nil {
		return "", err
	}

	var lines []string
	mounts := open.LoadOrder.Mounts
	loaded, hidden, ok := mounts.FindLoaded(place.RelativePath)
	if ok {
		lines = append(lines, fmt.Sprintf("The game reads %s, of %s.", loaded.Path, open.LoadOrder.DescribeOrigin(loaded.Origin)))
	}
	for _, file := range hidden {
		position, _ := mounts.FindFile(file.Path)
		hiding, _ := mounts.FindHiding(position)
		lines = append(lines, fmt.Sprintf("It does not read %s, of %s: %s.", file.Path,
			open.LoadOrder.DescribeOrigin(file.Origin), describeHiding(open.LoadOrder, hiding)))
	}
	if len(lines) == 0 {
		return "", fmt.Errorf("neither the game nor a mod has a file the game could read at %s; find_files finds files",
			place.RelativePath)
	}

	return strings.Join(lines, "\n"), nil
}

// hidingReasons are why the game does not read a file, with {} where the mod that hides it stands.
var hidingReasons = map[files.HidingRule]string{
	files.HidingReplacePath: "{} names its folder in replace_path, which leaves out what the game has there",
	files.HidingShadowed:    "{} has a file at the same path later in the load order, and the game reads that one",
	files.HidingUnmounted:   "it is in no folder the game reads",
}

func describeHiding(loadOrder *loadorder.LoadOrder, hiding files.Hiding) string {
	return strings.Replace(hidingReasons[hiding.HidingRule], "{}", loadOrder.DescribeOrigin(hiding.Root.Origin), 1)
}

// addViewImage adds view_image, the one tool that answers with a picture.
func (s *Service) addViewImage(server *sdk.Server, described *sdk.Tool) {
	sdk.AddTool(server, described, func(_ context.Context, _ *sdk.CallToolRequest, request pathRequest) (
		*sdk.CallToolResult, any, error,
	) {
		picture, err := s.drawImage(request.Path)
		if err != nil {
			return nil, nil, err
		}

		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.ImageContent{Data: picture, MIMEType: "image/png"}}}, nil, nil
	})
}

// drawImage returns an image file as a PNG no larger than an agent takes.
func (s *Service) drawImage(path string) ([]byte, error) {
	// Claude shrinks an image whose longer side is more, so the rest would be sent for nothing.
	const side = 1568

	_, place, err := s.findPlace(path)
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(place.Path)
	if err != nil {
		return nil, err
	}

	picture, err := texture.DecodeFitting(content, side)
	if err != nil {
		return nil, err
	}

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, err
	}

	return encoded.Bytes(), nil
}

// A newestFile is a text file as it is now, or as it would be with another text, with the load
// order that has it so. A change an agent has just made may not have reached the open workspace
// yet.
type newestFile struct {
	workspace.Place
	text      files.Text
	loadOrder *loadorder.LoadOrder
}

func (n newestFile) describeOrigin() string {
	if n.Origin == workspace.OriginAgentFolder {
		return "the agent folder"
	}

	return n.loadOrder.DescribeOrigin(n.Origin)
}

// readNewest returns the text file at a path, with the given text in place of its own unless that
// is "". A file that is not there is an error where no text is given.
func (s *Service) readNewest(path, given string) (newestFile, error) {
	open, place, err := s.findPlace(path)
	if err != nil {
		return newestFile{}, err
	}
	if place.IsFolder {
		return newestFile{}, fmt.Errorf("%s is a folder; list_folder lists it", place.Path)
	}
	if !place.Format.IsText() {
		return newestFile{}, fmt.Errorf("%s is not a text; view_image shows an image", place.Path)
	}

	text, err := open.ReadNewestText(place.Path)
	if err != nil {
		return newestFile{}, err
	}

	// An agent that writes the byte order mark a file begins with gives it too, and it is no letter
	// of the first key.
	given = strings.TrimPrefix(given, "\xef\xbb\xbf")
	isGone := text == (files.Text{})
	switch {
	case isGone && given == "":
		return newestFile{}, fmt.Errorf("there is no file %s; find_files finds files by name", place.Path)
	case isGone:
		text = files.NewText(place.RelativePath, given)
	case given != "":
		text.Text = given
	}

	loadOrder := open.LoadOrder.ReplaceTexts(map[string]files.Text{place.Path: text})

	return newestFile{Place: place, text: text, loadOrder: loadOrder}, nil
}

// findPlace returns the open workspace and the place of a path in it. A path outside the mods, the
// game and the agent folder is an error, so that the server reads nothing else of the computer.
func (s *Service) findPlace(path string) (*workspace.OpenWorkspace, workspace.Place, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, workspace.Place{}, err
	}

	if !filepath.IsAbs(path) {
		return nil, workspace.Place{}, fmt.Errorf("%q is no absolute path; read_guide with the topic workspace lists the "+
			"folders of the mods and the game", path)
	}

	place, err := s.workspace.FindPlace(filepath.Clean(path))
	if err != nil {
		return nil, workspace.Place{}, err
	}
	if place.RootFolder == "" && !files.IsWithin(open.Install.Folder, place.Path) {
		return nil, workspace.Place{}, fmt.Errorf("%s is in none of the mods, the game and the agent folder; read_guide "+
			"with the topic workspace lists their folders", path)
	}

	return open, place, nil
}

func (s *Service) isUnsaved(path string) bool {
	return slices.ContainsFunc(s.workspace.ListUnsavedTexts(), func(unsaved string) bool {
		return files.FoldPath(unsaved) == files.FoldPath(path)
	})
}
