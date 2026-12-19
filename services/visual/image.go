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

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/workspace"
)

// ReadImage returns what an image file says of itself: its size, its format and its mip levels.
func (s *Service) ReadImage(filePath string) (texture.ImageHeader, error) {
	return texture.ReadHeader(filePath)
}

// A DDSPlan is what Save as DDS would save, and the settings its dialog begins with.
type DDSPlan struct {
	Pictures []DDSPicture `json:"pictures"`

	// Formats are those to pick from: PMT's own, then those of the files that are replaced.
	Formats []DDSFormat `json:"formats"`

	// The settings are those of the files that are replaced where every picture replaces one and
	// they agree, so that MatchedCount of them were followed. Else it is 0 and they are PMT's own.
	DDSSettings
	MatchedCount int `json:"matchedCount"`
}

// DDSSettings are how a picture is saved as a DDS.
type DDSSettings struct {
	DXGI       uint32 `json:"dxgi"`
	HasMipmaps bool   `json:"hasMipmaps"`
}

// A DDSFormat is a pixel format a DDS can be saved in, DXGI being its number.
type DDSFormat struct {
	DXGI        uint32 `json:"dxgi"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// A DDSPicture is one image to save as a DDS.
type DDSPicture struct {
	Path string `json:"path"`

	// NewPath is the DDS it is saved as, beside it.
	NewPath string `json:"newPath"`

	// Replaced is the DDS whose place it takes: the one at NewPath, or the game's own that a mod's
	// is read in place of. Header is nil where there is none.
	Replaced string               `json:"replaced"`
	Header   *texture.ImageHeader `json:"header"`
}

// DescribeDDS returns what Save as DDS would save of an image, or of a folder's images that are no
// DDS yet.
func (s *Service) DescribeDDS(filePath string) (DDSPlan, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return DDSPlan{}, err
	}

	picturePaths := []string{filePath}
	if files.IsFolder(filePath) {
		places, err := s.workspace.ListFolder(filePath, workspace.FolderOptions{NoDotFolders: true})
		if err != nil {
			return DDSPlan{}, err
		}

		picturePaths = nil
		for _, place := range places {
			if place.Format == files.FormatImage && !strings.EqualFold(filepath.Ext(place.Path), ddsExtension) {
				picturePaths = append(picturePaths, place.Path)
			}
		}
	}

	plan := DDSPlan{Formats: slices.Clone(lookupFacts(open.Game).DDSFormats)}
	for _, picturePath := range picturePaths {
		picture, err := s.describePicture(picturePath)
		if err != nil {
			return DDSPlan{}, err
		}

		plan.Pictures = append(plan.Pictures, picture)
	}

	return matchReplaced(plan), nil
}

const ddsExtension = ".dds"

func (s *Service) describePicture(picturePath string) (DDSPicture, error) {
	picture := DDSPicture{Path: picturePath, NewPath: toDDSPath(picturePath)}
	place, err := s.workspace.FindPlace(picture.NewPath)
	if err != nil {
		return DDSPicture{}, err
	}

	isVanilla := func(file files.File) bool { return file.Origin == files.OriginVanilla }
	if files.IsFile(picture.NewPath) {
		picture.Replaced = picture.NewPath
	} else if position := slices.IndexFunc(place.Copies, isVanilla); position >= 0 {
		picture.Replaced = place.Copies[position].Path
	}

	// A DDS that cannot be read has no settings to follow.
	if header, err := texture.ReadHeader(picture.Replaced); err == nil {
		picture.Header = &header
	}

	return picture, nil
}

// matchReplaced returns a plan with the settings it begins with, and the formats of the files that
// are replaced among its own.
func matchReplaced(plan DDSPlan) DDSPlan {
	const replacedDescription = "The format of the DDS it replaces."

	plan.DXGI = plan.Formats[0].DXGI

	var replaced []DDSSettings
	for _, picture := range plan.Pictures {
		if picture.Header == nil {
			continue
		}

		// A DDS that names no format is uncompressed, as PMT's first is.
		dxgi := cmp.Or(picture.Header.DXGI, plan.Formats[0].DXGI)
		replaced = append(replaced, DDSSettings{DXGI: dxgi, HasMipmaps: picture.Header.Mipmaps > 1})
		if !slices.ContainsFunc(plan.Formats, func(format DDSFormat) bool { return format.DXGI == dxgi }) {
			plan.Formats = append(plan.Formats, DDSFormat{
				DXGI: dxgi, Label: picture.Header.PixelFormat, Description: replacedDescription,
			})
		}
	}

	if len(replaced) == len(plan.Pictures) && len(slices.Compact(slices.Clone(replaced))) == 1 {
		plan.DDSSettings, plan.MatchedCount = replaced[0], len(replaced)
	}

	return plan
}

// WriteDDS saves each image as a DDS beside it, in place of one that is there, and returns the
// files it wrote. Where one cannot be saved those before it stay, and the error says which and why.
func (s *Service) WriteDDS(picturePaths []string, settings DDSSettings) ([]string, error) {
	var written []string
	for _, picturePath := range picturePaths {
		if err := s.writeDDS(picturePath, settings); err != nil {
			return written, fmt.Errorf("%s was not saved, the %d before it were: %w",
				filepath.Base(picturePath), len(written), err)
		}

		written = append(written, toDDSPath(picturePath))
	}

	return written, nil
}

func (s *Service) writeDDS(picturePath string, settings DDSSettings) error {
	if err := s.workspace.VerifyWritable(picturePath); err != nil {
		return err
	}

	content, err := os.ReadFile(picturePath)
	if err != nil {
		return err
	}

	encoded, err := encodeDDS(content, settings)
	if err != nil {
		return err
	}

	return files.WriteContent(toDDSPath(picturePath), encoded)
}

// encodeDDS returns the content of an image file as that of a DDS.
func encodeDDS(content []byte, settings DDSSettings) ([]byte, error) {
	picture, err := texture.Decode(content, 0)
	if err != nil {
		return nil, err
	}

	return texture.EncodeDDS(picture, settings.DXGI, settings.HasMipmaps)
}

func toDDSPath(picturePath string) string {
	return strings.TrimSuffix(picturePath, filepath.Ext(picturePath)) + ddsExtension
}

// WritePNG writes a picture the frontend painted, a PNG, to the file the user picked.
func (s *Service) WritePNG(filePath string, content []byte) error {
	if _, err := png.DecodeConfig(bytes.NewReader(content)); err != nil {
		return err
	}

	return files.WriteContent(filePath, content)
}
