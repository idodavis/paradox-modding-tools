package visual

import (
	"bytes"
	"cmp"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/workspace"
)

// PictureFiles describes the source images Save as DDS will encode and the default format matched
// from existing DDS files.
type PictureFiles struct {
	Pictures   []workspace.Place   `json:"pictures"`
	Names      []string            `json:"names"`
	References map[string]DDS      `json:"references"`
	Formats    []texture.DDSFormat `json:"formats"`
	Format     uint32              `json:"format"`
	Mipmaps    bool                `json:"mipmaps"`
	Matched    int                 `json:"matched"`
}

// DDS pairs an existing DDS file's workspace place with its decoded header.
type DDS struct {
	Place  workspace.Place `json:"place"`
	Header texture.Header  `json:"header"`
}

// FindPictureFiles returns the source images Save as DDS will encode for filePath (one image file
// or every non-DDS image directly in a folder), matched with any existing sibling or vanilla DDS
// headers.
func (s *Service) FindPictureFiles(filePath string) (PictureFiles, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return PictureFiles{}, err
	}

	formats, err := texture.DDSFormats()
	if err != nil || len(formats) == 0 {
		return PictureFiles{}, fmt.Errorf("load dds formats: %w", err)
	}

	pictures := []workspace.Place{ws.Locate(filePath)}
	if files.IsFolder(filePath) {
		pictures, err = listFolderPictures(ws, filePath)
		if err != nil {
			return PictureFiles{}, err
		}
	}

	pictureFiles := PictureFiles{
		Pictures:   pictures,
		Names:      make([]string, len(pictures)),
		References: map[string]DDS{},
		Formats:    slices.Clone(formats),
		Format:     formats[0].DXGI,
	}

	for i, picture := range pictures {
		target := toDDSPath(picture.Path)
		pictureFiles.Names[i] = filepath.Base(target)
		place, ok := ws.Locate(target), files.IsFile(target)
		if !ok {
			copies := s.Workspace.ListCopies(target)
			vanillaIdx := slices.IndexFunc(copies, func(copyPlace workspace.Place) bool {
				return copyPlace.Origin == game.OriginVanilla
			})
			if vanillaIdx < 0 {
				continue
			}

			place = copies[vanillaIdx]
		}

		if header, err := s.Workspace.ReadHeader(place.Path); err == nil {
			pictureFiles.References[picture.Path] = DDS{Place: place, Header: header}
		}
	}

	matchDDSSettings(&pictureFiles, formats[0].DXGI)

	return pictureFiles, nil
}

// WriteDDS encodes each source image in paths beside itself as a DDS file in dxgi format, returning
// every written DDS path (and on failure, any paths written before the failure).
func (s *Service) WriteDDS(paths []string, dxgi uint32, mipmaps bool) ([]string, error) {
	ddsPaths := []string{}
	for _, srcPath := range paths {
		encoded, err := encodePicture(srcPath, dxgi, mipmaps)
		if err == nil {
			err = s.Workspace.WriteBytes(toDDSPath(srcPath), encoded)
		}

		if err != nil {
			failure := fmt.Errorf("%s was not saved: %w", filepath.Base(srcPath), err)
			if len(ddsPaths) > 0 {
				saved := lang.Plural(len(ddsPaths), "picture", "pictures")
				failure = fmt.Errorf("%w (%s saved before it)", failure, saved)
			}

			return ddsPaths, failure
		}

		ddsPaths = append(ddsPaths, toDDSPath(srcPath))
	}

	return ddsPaths, nil
}

// ExportPNG validates PNG bytes rendered by the frontend and writes them to target.
func (s *Service) ExportPNG(target string, content []byte) error {
	if _, err := png.DecodeConfig(bytes.NewReader(content)); err != nil {
		return fmt.Errorf("picture is not a PNG: %w", err)
	}

	return os.WriteFile(target, content, 0o644)
}

func matchDDSSettings(pictureFiles *PictureFiles, defaultDXGI uint32) {
	format, mipmaps, agreed, count := defaultDXGI, false, true, 0
	for _, picture := range pictureFiles.Pictures {
		reference, ok := pictureFiles.References[picture.Path]
		if !ok {
			agreed = false

			continue
		}

		header := reference.Header
		isListed := slices.ContainsFunc(pictureFiles.Formats, func(row texture.DDSFormat) bool {
			return row.DXGI == header.DXGI
		})
		if header.DXGI != 0 && !isListed {
			pictureFiles.Formats = append(pictureFiles.Formats, texture.DDSFormat{
				DXGI:        header.DXGI,
				Label:       header.PixelFormat,
				Description: "The format of the DDS it replaces.",
			})
		}

		own := cmp.Or(header.DXGI, defaultDXGI)
		ownMipmaps := header.Mipmaps > 1
		if count == 0 {
			format, mipmaps = own, ownMipmaps
		}

		agreed = agreed && own == format && ownMipmaps == mipmaps
		count++
	}

	if agreed && count > 0 {
		pictureFiles.Format = format
		pictureFiles.Mipmaps = mipmaps
		pictureFiles.Matched = count
	}
}

func listFolderPictures(ws *workspace.Workspace, folder string) ([]workspace.Place, error) {
	if _, ok := ws.Index.FindRoot(folder); !ok {
		return nil, fmt.Errorf("%s is outside the workspace", folder)
	}

	children, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}

	pictures := []workspace.Place{}
	for _, child := range children {
		name := child.Name()
		if !child.IsDir() && texture.IsImage(name) && !strings.EqualFold(filepath.Ext(name), ".dds") {
			pictures = append(pictures, ws.Locate(filepath.Join(folder, name)))
		}
	}

	return pictures, nil
}

func encodePicture(srcPath string, dxgi uint32, mipmaps bool) ([]byte, error) {
	content, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, err
	}

	picture, err := texture.Decode(content, 0)
	if err != nil {
		return nil, err
	}

	return texture.EncodeDDS(picture, dxgi, mipmaps)
}

func toDDSPath(srcPath string) string {
	return strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".dds"
}
