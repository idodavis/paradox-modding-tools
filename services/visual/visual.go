// Package visual is the service of the Visual view and Save as DDS.
//
// For a coat-of-arms script file, [Service.ListCoats] lists the coats the file defines, and
// [Service.ResolveCoat] resolves one coat into its layers, colors, masks, shading and placements.
// [Service.ListColors], [Service.ListTextures] and [Service.ListFrames] supply the game's named
// colors, layer textures and preview frame masks.
//
// The Visual view edits a coat file through the editor's open model rather than writing to disk
// itself: [Service.AddLayer], [Service.MoveLayer], [Service.AddInstance], [Service.RemoveBlock],
// [Service.EditProperties] and [Service.PasteCoat] return text edits for the editor to apply.
// [Service.ReadCoatScript] returns the script inside a coat's braces, without the file's constants,
// while [Service.CreateCoatFile] and [Service.CopyCoat] create new coat files in a mod.
//
// For image files and folders, [Service.FindPictureFiles] matches source images with existing DDS
// headers, [Service.WriteDDS] encodes them in a chosen DXGI format, and [Service.ExportPNG] writes
// a rendered PNG to disk. The service sends no events and runs no background work.
package visual

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// A Service resolves and edits coats of arms and encodes mod images as DDS files.
type Service struct {
	Workspace *workspace.Service
}

// A ListedCoat is one coat-of-arms definition written in a file.
type ListedCoat struct {
	Key   string       `json:"key"`
	Title string       `json:"title"`
	Range jomini.Range `json:"range"`
}

// A ListedImage is one image file offered by a texture picker or preview frame list.
type ListedImage struct {
	Label string          `json:"label"`
	Place workspace.Place `json:"place"`
}

// A NamedColor is one of the game's named colors formatted as CSS for the color picker.
type NamedColor struct {
	Name string `json:"name"`
	CSS  string `json:"css"`
}

// ListCoats returns the coats of arms defined in filePath, in the order written.
func (s *Service) ListCoats(filePath string) ([]ListedCoat, error) {
	ws, err := s.Workspace.OpenWorkspaceFor(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	if !place.Format.IsScript() {
		return []ListedCoat{}, nil
	}

	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	coats := []ListedCoat{}
	for i := range document.Records {
		def := document.Records[i].Definition
		if !definesOwn(&document.Records[i], lang.CoatDatabase) {
			continue
		}

		coats = append(coats, ListedCoat{
			Key:   def.Name,
			Title: ws.LookupStatementTitle(tree, def.Statement, def.ToReference()),
			Range: jomini.ToRange(tree.Src, tree.Lines, tree.Statements[def.Statement].Span),
		})
	}

	return coats, nil
}

// ListColors returns the game's named colors in the open workspace, or an empty slice when no
// workspace is open.
func (s *Service) ListColors() []NamedColor {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return []NamedColor{}
	}

	colors := []NamedColor{}
	for _, winner := range ws.Index.ListKept(ws.Schema, lang.NamedColorsDatabase) {
		file := ws.Index.File(winner.Site)
		occ := ws.Index.Occurrence(winner.Site)
		tree, err := ws.LoadTree(file.Path)
		if err != nil || int(occ.Statement) >= len(tree.Statements) {
			continue
		}

		if parsed, ok := jomini.ToColor(tree, occ.Statement); ok {
			colors = append(colors, NamedColor{
				Name: ws.Index.ToReference(winner.Site).Name,
				CSS:  parsed.ToCSS(),
			})
		}
	}

	return colors
}

// openCoatRules opens the workspace for the file at filePath, or for none if it is "".
func (s *Service) openCoatRules(filePath string) (*workspace.Workspace, coatRules, error) {
	ws, err := s.Workspace.OpenWorkspaceFor(filePath)
	if err != nil {
		return nil, coatRules{}, err
	}

	rules, err := lookupCoatRules(ws.Game.ID)
	if err != nil {
		return nil, coatRules{}, err
	}

	return ws, rules, nil
}

// ListTextures returns the loaded texture files available for a coat layer role, sorted by file
// name without duplicates.
func (s *Service) ListTextures(role string) []ListedImage {
	ws, _, err := s.openCoatRules("")
	if err != nil {
		return []ListedImage{}
	}

	folder := lang.CoatTextureFolders[role]
	if folder == "" {
		return []ListedImage{}
	}

	return listFolderImages(ws, folder)
}

// ListFrames returns the preview frame masks configured for the open workspace's game.
func (s *Service) ListFrames() []ListedImage {
	ws, rules, err := s.openCoatRules("")
	if err != nil {
		return []ListedImage{}
	}

	frames := []ListedImage{}
	for _, frameRule := range rules.Frames {
		mask := frameRule.Mask
		if frameRule.Define != "" {
			defineValue := ws.Index.LookupDefine(ws.Schema, "", frameRule.Define)
			if defineValue == "" {
				continue
			}

			mask = fmt.Sprintf(frameRule.Mask, defineValue)
		}

		if resolvedPath, ok := ws.Index.ResolveTexture(mask); ok {
			frames = append(frames, ListedImage{
				Label: frameRule.Label,
				Place: ws.Locate(resolvedPath),
			})
		}
	}

	return frames
}

func listFolderImages(ws *workspace.Workspace, folder string) []ListedImage {
	images := []ListedImage{}
	for _, file := range ws.Index.ListLoaded(folder+"/", game.FormatImage) {
		rel := file.StageRelativePath()
		if strings.EqualFold(path.Dir(rel), folder) {
			images = append(images, ListedImage{
				Label: path.Base(rel),
				Place: ws.Locate(file.Path),
			})
		}
	}

	slices.SortFunc(images, func(first, second ListedImage) int {
		return cmp.Compare(first.Label, second.Label)
	})

	return slices.CompactFunc(images, func(first, second ListedImage) bool {
		return first.Label == second.Label
	})
}
