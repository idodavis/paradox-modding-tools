package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/health"
	"paradox-modding-tools/services/publish"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/workspace"
)

type coatRequest struct {
	Path  string            `json:"path" jsonschema:"the file's absolute path"`
	Key   string            `json:"key" jsonschema:"the coat's key, as list_symbols gives it"`
	Picks map[string]string `json:"picks,omitempty" jsonschema:"for a coat, the option each of its random lists is drawn at"`
}

type copyRequest struct {
	Path        string `json:"path" jsonschema:"the absolute path of the game's file, or another mod's"`
	Line        int    `json:"line,omitempty" jsonschema:"the line of the definition to copy; leave it out to copy the whole file"`
	Column      int    `json:"column,omitempty" jsonschema:"the column of the definition's key; 1 if left out"`
	Mod         string `json:"mod" jsonschema:"the id of the mod the copy goes in"`
	AccessToken string `json:"accessToken,omitempty" jsonschema:"the preview's accessToken, which makes the change"`
}

type fixRequest struct {
	Path        string `json:"path" jsonschema:"the file's absolute path"`
	Line        int    `json:"line,omitempty" jsonschema:"the line of the diagnostic to fix; leave it out to list every fix the file has"`
	AccessToken string `json:"accessToken,omitempty" jsonschema:"the preview's accessToken, which makes the change"`
}

type formatRequest struct {
	Path        string `json:"path" jsonschema:"the file's absolute path"`
	AccessToken string `json:"accessToken,omitempty" jsonschema:"the preview's accessToken, which makes the change"`
}

type listingRequest struct {
	Mod string `json:"mod" jsonschema:"the mod's id"`
	Key string `json:"key,omitempty" jsonschema:"the game version of an older listing; leave it out for the mod's own"`
}

type listingWriteRequest struct {
	listingRequest
	Title       string `json:"title,omitempty" jsonschema:"the new title; leave it out to keep the title"`
	Description string `json:"description,omitempty" jsonschema:"the new description, in BBCode; leave it out to keep it"`
	Changelog   string `json:"changelog,omitempty" jsonschema:"the next change note, in BBCode; leave it out to keep it"`
	AccessToken string `json:"accessToken,omitempty" jsonschema:"the preview's accessToken, which makes the change"`
}

type listingAnswer struct {
	publish.Listing
	ChangeNotes []publish.ChangeNote `json:"changeNotes"`
}

type fixRow struct {
	Line  int    `json:"line"`
	Title string `json:"title"`
	Code  string `json:"code"`
}

// imageSide caps pictures sent to agents at 1568 px, matching Claude's maximum unscaled side.
const imageSide = 1568

func (s *Service) addGameTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "read_error_log",
		Title:       "Read the game's error log",
		Annotations: readsOnly,
		Description: "Reads the game's error log from its last run, as Health lists it: each line " +
			"as a diagnostic, with the file and line it names, when the game wrote the log, and " +
			"the mods that run did not load. The log is long, so give a search text, such as a " +
			"file's or an event's key, to read the lines that hold it.",
	}, answer(s.readErrorLog))

	sdk.AddTool(server, &sdk.Tool{
		Name:  "launch_game",
		Title: "Start the game",
		Description: "Starts the game with its debug flag, as Steam starts it, and answers once " +
			"it has started. The game takes a while to load; read_error_log reads what it wrote " +
			"after.",
	}, answer(func(struct{}) (string, error) {
		return "The game is starting. Its error log is written as it loads.", s.Workspace.Launch()
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "view_image",
		Title:       "Look at a picture",
		Annotations: readsOnly,
		Description: "Shows a DDS, PNG or TGA file of the workspace or the game as a picture.",
	}, s.viewImage)

	sdk.AddTool(server, &sdk.Tool{
		Name:        "resolve_coat",
		Title:       "Read a coat of arms as it is drawn",
		Annotations: readsOnly,
		Description: "Gives one coat of arms of a file as PMT's Visual view draws it: its " +
			"pattern, colors and emblems, layer by layer.",
	}, answer(func(request coatRequest) (visual.Coat, error) {
		return s.Visual.ResolveCoat(request.Path, request.Key, request.Picks)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_copies",
		Title:       "List a file's copies",
		Annotations: readsOnly,
		Description: "Lists every copy of a file in load order, the game's first: the game's " +
			"file and each mod's at the same path. The last one listed is the one the game keeps.",
	}, answer(func(request fileRequest) ([]workspace.Place, error) {
		return s.Workspace.ListCopies(request.Path), nil
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_folder",
		Title:       "List a folder",
		Annotations: readsOnly,
		Description: "Lists what a folder of the workspace or the game holds, folders first.",
	}, answer(func(request fileRequest) ([]workspace.Place, error) {
		return s.Workspace.ListFolder(request.Path)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "find_files",
		Title:       "Find files by name",
		Annotations: readsOnly,
		Description: "Finds the files of the workspace and the game whose path holds the search " +
			"characters in order, the best match first.",
	}, answer(func(request searchRequest) ([]workspace.Place, error) {
		return s.Search.SearchFiles(request.Search, resolveLimit(request.Limit, defaultLimit)), nil
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_dlc",
		Title:       "List the game's DLC",
		Annotations: readsOnly,
		Description: "Lists the DLCs of the workspace's game install, each with its Steam id and " +
			"name.",
	}, answer(func(struct{}) ([]publish.DLC, error) {
		return s.Publish.ListDLC()
	}))
}

func (s *Service) addChangeTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:  "override",
		Title: "Copy the game's definition into a mod",
		Description: "Copies a definition of the game, or a whole game file, into a mod so that " +
			"the game keeps the mod's copy. Without an accessToken it answers with the change and " +
			"an accessToken; called again with the accessToken, it makes it.",
	}, answer(s.override))

	sdk.AddTool(server, &sdk.Tool{
		Name:  "fix",
		Title: "Apply PMT's quick fix",
		Description: "Lists the quick fixes PMT has for a file's diagnostics, or with a line " +
			"makes the fix of the diagnostic there. With a line and no accessToken it answers " +
			"with the edits and an accessToken; called again with the accessToken, it makes them.",
	}, answer(s.fix))

	sdk.AddTool(server, &sdk.Tool{
		Name:  "format",
		Title: "Format a script file",
		Description: "Formats a script file as PMT's editor does, keeping its indentation. " +
			"Without an accessToken it answers with the edits and an accessToken; called again " +
			"with the accessToken, it makes them.",
	}, answer(s.format))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "read_listing",
		Title:       "Read a mod's Workshop listing",
		Annotations: readsOnly,
		Description: "Reads a mod's Workshop listing as PMT keeps it: its title, description and " +
			"tags, and the drafts of its next change note, from git and from the mod's changelog " +
			"file.",
	}, answer(s.readListing))

	sdk.AddTool(server, &sdk.Tool{
		Name:  "write_listing",
		Title: "Write a mod's Workshop listing",
		Description: "Writes the title, the description or the next change note of a mod's " +
			"Workshop listing, as PMT keeps them in the mod's folder. Nothing is published: the " +
			"user does that in PMT. Without an accessToken it answers with the texts and an " +
			"accessToken; called again with the accessToken, it writes them.",
	}, answer(s.writeListing))
}

func (s *Service) readErrorLog(request searchRequest) (health.ErrorLog, error) {
	errorLog, err := s.Health.ListErrorLog()
	errorLog.Diagnostics = pickRows(
		errorLog.Diagnostics,
		request.Search,
		request.Limit,
		func(diag health.Diagnostic) string {
			return joinSentence(diag.Sentence)
		},
	)

	return errorLog, err
}

func joinSentence(segments []facts.SentenceSegment) string {
	var buf strings.Builder
	for _, seg := range segments {
		buf.WriteString(seg.Text)
	}

	return buf.String()
}

func (s *Service) viewImage(
	_ context.Context, _ *sdk.CallToolRequest, request fileRequest,
) (*sdk.CallToolResult, any, error) {
	if _, err := s.locateFile(request.Path); err != nil {
		return nil, nil, err
	}

	content, err := os.ReadFile(request.Path)
	if err != nil {
		return nil, nil, err
	}

	header, err := texture.ReadHeader(request.Path)
	if err != nil {
		return nil, nil, err
	}

	// Prefer the DDS file's own authored mip levels before software shrinking.
	mipLevel := 0
	for mipLevel+1 < header.Mipmaps && max(header.Width, header.Height)>>mipLevel > imageSide {
		mipLevel++
	}

	picture, err := texture.Decode(content, mipLevel)
	if err != nil {
		return nil, nil, err
	}

	if longest := max(picture.Bounds().Dx(), picture.Bounds().Dy()); longest > imageSide {
		picture = texture.Shrink(picture, float64(imageSide)/float64(longest))
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		return nil, nil, err
	}

	imagePart := &sdk.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"}

	return &sdk.CallToolResult{Content: []sdk.Content{imagePart}}, nil, nil
}

func (s *Service) override(request copyRequest) (any, error) {
	if request.AccessToken != "" {
		return s.confirm(request.AccessToken)
	}

	if err := s.verifyMod(request.Mod); err != nil {
		return nil, err
	}

	if request.Line == 0 {
		return s.preview(nil, request, func() (any, error) {
			return s.Workspace.CreateCopy(request.Path, request.Mod)
		})
	}

	fix, err := s.Editor.BuildOverride(request.Path, request.Line, max(request.Column, 1), request.Mod)
	if err != nil || fix == nil {
		return nil, errors.Join(
			err, errors.New("no definition the game keeps one copy of is at this position"),
		)
	}

	return s.previewFix(*fix)
}

func (s *Service) fix(request fixRequest) (any, error) {
	if request.AccessToken != "" {
		return s.confirm(request.AccessToken)
	}

	diagnostics, err := s.Editor.Judge(request.Path)
	if err != nil {
		return nil, err
	}

	if request.Line > 0 {
		diagnostics = slices.DeleteFunc(diagnostics, func(diag jomini.Diagnostic) bool {
			return diag.Range.StartLine != request.Line
		})
	}

	fixes, err := s.Editor.ListFixes(request.Path, diagnostics)
	if err != nil {
		return nil, err
	}

	if request.Line == 0 {
		rows := make([]fixRow, len(fixes))
		for pos, fix := range fixes {
			rows[pos] = fixRow{
				Title: fix.Title,
				Code:  fix.Code,
				Line:  findDiagnosticLine(diagnostics, fix.Code),
			}
		}

		return rows, nil
	}

	if len(fixes) == 0 {
		return nil, fmt.Errorf(
			"PMT has no quick fix for a diagnostic on line %d; diagnose lists the diagnostics",
			request.Line,
		)
	}

	return s.previewFix(fixes[0])
}

func findDiagnosticLine(diagnostics []jomini.Diagnostic, code string) int {
	for _, diag := range diagnostics {
		if diag.Code == code {
			return diag.Range.StartLine
		}
	}

	return 0
}

func (s *Service) previewFix(fix editor.Fix) (any, error) {
	return s.preview(slices.Collect(maps.Keys(fix.Edits)), fix, func() (any, error) {
		if fix.Creates != "" && !isFile(fix.Creates) {
			if err := s.Workspace.CreateFile(fix.Creates); err != nil {
				return nil, err
			}
		}

		return s.writeEdits(fix.Edits)
	})
}

func isFile(path string) bool {
	stat, err := os.Stat(path)

	return err == nil && !stat.IsDir()
}

func (s *Service) format(request formatRequest) (any, error) {
	if request.AccessToken != "" {
		return s.confirm(request.AccessToken)
	}

	size, _ := s.Workspace.Config.LookupSetting("", "code.indentation")
	unit, _ := s.Workspace.Config.LookupSetting("", "code.indentWith")
	tabSize, _ := strconv.Atoi(size)

	edits, err := s.Editor.Format(request.Path, tabSize, unit == "spaces")
	if err != nil {
		return nil, err
	}

	if len(edits) == 0 {
		return nil, errors.New("the file needs no formatting, or is no script file PMT can parse")
	}

	change := map[string][]editor.Edit{request.Path: edits}

	return s.preview([]string{request.Path}, change, func() (any, error) {
		return s.writeEdits(change)
	})
}

func (s *Service) readListing(request listingRequest) (listingAnswer, error) {
	listing, err := s.Publish.ReadListing(request.Mod, request.Key)
	if err != nil {
		return listingAnswer{}, err
	}

	notes, _ := s.Publish.ListChangeNotes(request.Mod, request.Key)

	return listingAnswer{Listing: listing, ChangeNotes: notes}, nil
}

func (s *Service) writeListing(request listingWriteRequest) (any, error) {
	if request.AccessToken != "" {
		return s.confirm(request.AccessToken)
	}

	listing, err := s.Publish.ReadListing(request.Mod, request.Key)
	if err != nil {
		return nil, err
	}

	if request.Title == "" && request.Description == "" && request.Changelog == "" {
		return nil, errors.New("give a title, a description or a changelog to write")
	}

	if request.Title != "" {
		listing.Title = request.Title
	}

	if request.Description != "" {
		listing.Description = request.Description
	}

	if request.Changelog != "" {
		listing.Changelog = request.Changelog
	}

	return s.preview(nil, request, func() (any, error) {
		return "written", s.Publish.WriteListing(request.Mod, request.Key, listing)
	})
}
