// Package texture reads the images the games ship and writes pictures as DDS
// files. It reads an image's header without its pixels, decodes one mip level
// of it, scales a picture down, and finds the image file that a path written
// in script names.
//
// The bytes say the format, whatever the extension:
//
//   - A DDS opens with "DDS ". dds-go reads its headers and decodes its
//     levels, in every format dds-go knows: BC1 to BC7, the uncompressed
//     formats and the float ones.
//   - A PNG and a JPEG open with their own magic bytes. The standard library
//     reads the header of both and decodes a PNG. A JPEG is read for its
//     header alone.
//   - Any other bytes are a TGA when their first 18 bytes are a TGA header of
//     true color or gray, raw or run-length encoded, of 8 to 32 bits a pixel,
//     with a size. pdx-asset-go's texture package decodes it.
//
// A legacy DDS whose pixels only bit masks describe, such as one of 24 bits a
// pixel, has no DXGI format, so its header names none.
//
// Resolve tries a path as script writes it, then with each other extension
// the game accepts, .dds, .png and .tga in that order.
//
// # Robustness
//
// Decode and EncodeDDS refuse an image past 16,384 pixels on a side, which is
// Direct3D's limit. Decode refuses a level the image does not have, a DDS
// format dds-go does not decode, with an error that names the format, and
// data that ends before its last pixel. ReadHeader and Decode refuse a TGA of
// palette indices, which pdx-asset-go does not read, and bytes that are not a
// DDS, TGA, PNG or JPEG.
package texture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	dds "github.com/kaiser-chris/dds-go"
	pdxtexture "github.com/kaiser-chris/pdx-asset-go/texture"

	"paradox-modding-tools/internal/facts"
)

// Header is what an image file says about itself before its pixels.
type Header struct {
	// Format is dds, tga, png or jpeg.
	Format string `json:"format"`

	Width  int `json:"width"`
	Height int `json:"height"`

	// Mipmaps is the number of mip levels, 1 for all but a DDS.
	Mipmaps int `json:"mipmaps"`

	// PixelFormat and DXGI are a DDS's DXGI format by name and by number.
	// Both are empty for other images and for a DDS described only by bit
	// masks.
	PixelFormat string `json:"pixelFormat"`
	DXGI        uint32 `json:"dxgi"`

	Bytes int64 `json:"bytes"`
}

// DDSFormat is one pixel format a picture can be written in as a DDS.
type DDSFormat struct {
	DXGI        uint32 `json:"dxgi" yaml:"dxgi"`
	Label       string `json:"label" yaml:"label"`
	Description string `json:"description" yaml:"description"`
}

// DDSFormats returns the DDS formats offered when saving an image as DDS.
func DDSFormats() ([]DDSFormat, error) {
	return facts.App[DDSFormat]("", "dds_formats")
}

// tgaHeaderSize is the size of a TGA header, which is also enough of any
// file to tell the formats apart.
const tgaHeaderSize = 18

// extensions are the image extensions the game accepts, in Resolve's order.
var extensions = []string{".dds", ".png", ".tga"}

var errUnknown = errors.New("not a DDS, TGA, PNG or JPEG")

// ReadHeader reads an image file's header without its pixels.
func ReadHeader(path string) (Header, error) {
	file, err := os.Open(path)
	if err != nil {
		return Header{}, err
	}

	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return Header{}, err
	}

	header, err := decodeHeader(file)
	if err != nil {
		return Header{}, fmt.Errorf("%s: %w", path, err)
	}

	header.Bytes = stat.Size()

	return header, nil
}

var (
	ddsMagic  = []byte("DDS ")
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	jpegMagic = []byte("\xff\xd8\xff")
)

// decodeHeader decodes the header of the image at the reader's start, telling
// the format from its first bytes.
func decodeHeader(reader io.ReadSeeker) (Header, error) {
	head := make([]byte, tgaHeaderSize)

	// a file shorter than a TGA header may still be another format
	count, err := io.ReadFull(reader, head)
	short := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
	if err != nil && !short {
		return Header{}, err
	}

	head = head[:count]

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return Header{}, err
	}

	switch {
	case bytes.HasPrefix(head, ddsMagic):
		return decodeDDSHeader(reader)

	case bytes.HasPrefix(head, pngMagic), bytes.HasPrefix(head, jpegMagic):
		config, format, err := image.DecodeConfig(reader)
		if err != nil {
			return Header{}, err
		}

		return Header{Format: format, Width: config.Width, Height: config.Height, Mipmaps: 1}, nil
	}

	return decodeTGAHeader(head)
}

func decodeDDSHeader(reader io.Reader) (Header, error) {
	file, err := dds.ReadHeader(reader)
	if err != nil {
		return Header{}, err
	}

	header := Header{Format: "dds", Width: file.Width, Height: file.Height, Mipmaps: file.MipLevels}
	if !file.Masked() {
		header.PixelFormat, header.DXGI = file.Format.String(), uint32(file.Format)
	}

	return header, nil
}

// tgaTypes are the TGA types pdx-asset-go reads: true color and gray, raw or
// run-length encoded. tgaPaletteTypes hold palette indices, which it does
// not read.
var (
	tgaTypes        = []byte{2, 3, 10, 11}
	tgaPaletteTypes = []byte{1, 9}
)

// tgaDepths are the bits per pixel a TGA may have.
var tgaDepths = []byte{8, 16, 24, 32}

// decodeTGAHeader decodes a TGA header. A TGA has no magic bytes, so other
// bytes count as one only when they make a valid header.
func decodeTGAHeader(head []byte) (Header, error) {
	if len(head) < tgaHeaderSize {
		return Header{}, errUnknown
	}

	width := int(binary.LittleEndian.Uint16(head[12:]))
	height := int(binary.LittleEndian.Uint16(head[14:]))
	known := head[1] == 0 && slices.Contains(tgaTypes, head[2]) && slices.Contains(tgaDepths, head[16]) &&
		width > 0 && height > 0

	switch {
	case head[1] == 1 && slices.Contains(tgaPaletteTypes, head[2]):
		return Header{}, errors.New("a TGA of palette indices, which PMT does not read")
	case !known:
		return Header{}, errUnknown
	}

	return Header{Format: "tga", Width: width, Height: height, Mipmaps: 1}, nil
}

// Decode decodes one mip level of an image, mipLevel 0 being the full size.
func Decode(data []byte, mipLevel int) (image.Image, error) {
	header, err := decodeHeader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	if mipLevel < 0 || mipLevel >= header.Mipmaps {
		return nil, fmt.Errorf("the image has %d mip levels, so no mip level %d", header.Mipmaps, mipLevel)
	}

	switch header.Format {
	case "dds":
		if err := checkSides(header.Width, header.Height); err != nil {
			return nil, err
		}

		return decodeDDS(data, mipLevel)

	case "tga":
		return decodeTGA(data)

	case "png":
		return png.Decode(bytes.NewReader(data))

	case "jpeg":
		return jpeg.Decode(bytes.NewReader(data))
	}

	return nil, errUnknown
}

// DecodeFrame decodes one 1-based frame of a sprite sheet whose cells have the
// given pixel size. An image smaller than one cell is returned whole.
func DecodeFrame(data []byte, size image.Point, frame int) (image.Image, error) {
	sheet, err := Decode(data, 0)
	if err != nil {
		return nil, err
	}

	whole := sheet.Bounds()
	if size.X < 1 || size.Y < 1 || size.X > whole.Dx() || size.Y > whole.Dy() {
		return sheet, nil
	}

	columns := whole.Dx() / size.X
	rows := whole.Dy() / size.Y
	position := min(max(frame, 1), columns*rows) - 1
	start := whole.Min.Add(image.Pt((position%columns)*size.X, (position/columns)*size.Y))
	picture := image.NewNRGBA(image.Rectangle{Max: size})
	draw.Draw(picture, picture.Bounds(), sheet, start, draw.Src)

	return picture, nil
}

// DecodeFitting decodes an image no larger than a picture whose longer side
// is the given number of pixels needs: the smallest mip level that large,
// shrunk to that size. An image smaller than that is decoded whole.
func DecodeFitting(data []byte, side int) (image.Image, error) {
	header, err := decodeHeader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	longer, mipLevel := max(header.Width, header.Height), 0
	for mipLevel+1 < header.Mipmaps && longer>>(mipLevel+1) >= side {
		mipLevel++
	}

	picture, err := Decode(data, mipLevel)
	if err != nil {
		return nil, err
	}

	bounds := picture.Bounds()
	if decoded := max(bounds.Dx(), bounds.Dy()); decoded > side {
		return Shrink(picture, float64(side)/float64(decoded)), nil
	}

	return picture, nil
}

// sideLimit is Direct3D's limit on an image's side, in pixels.
const sideLimit = 16384

func checkSides(width, height int) error {
	if width > sideLimit || height > sideLimit {
		return fmt.Errorf("%d by %d pixels is past the %d limit on a side", width, height, sideLimit)
	}

	return nil
}

// decodeDDS decodes a mip level of a DDS's first image; for a cubemap, its
// first face.
func decodeDDS(data []byte, mipLevel int) (image.Image, error) {
	file, err := dds.Parse(data)
	if err != nil {
		return nil, err
	}

	return file.Decode(0, mipLevel)
}

func decodeTGA(data []byte) (image.Image, error) {
	pixels, err := pdxtexture.DecodeTGA(data)
	if err != nil {
		return nil, err
	}

	// the pixels are non-premultiplied RGBA, top row first, which is
	// image.NRGBA's layout
	bounds := image.Rect(0, 0, pixels.Width, pixels.Height)

	return &image.NRGBA{Pix: pixels.Data, Stride: 4 * pixels.Width, Rect: bounds}, nil
}

// EncodeDDS writes a picture as a DDS in a DXGI format, 0 meaning
// R8G8B8A8_UNORM. With mipmaps, every level down to one pixel is written.
func EncodeDDS(picture image.Image, dxgi uint32, mipmaps bool) ([]byte, error) {
	size := picture.Bounds().Size()
	if err := checkSides(size.X, size.Y); err != nil {
		return nil, err
	}

	options := &dds.EncodeOptions{Format: dds.Format(dxgi), Quality: dds.QualityDefault}
	if mipmaps {
		options.MipLevels = dds.AllMipLevels
	}

	var file bytes.Buffer
	if err := dds.Encode(&file, picture, options); err != nil {
		return nil, err
	}

	return file.Bytes(), nil
}

// Shrink returns a copy of a picture with each side multiplied by a scale
// under 1, each side at least one pixel. Each pixel of the copy is the average
// of the pixels it covers.
func Shrink(picture image.Image, scale float64) image.Image {
	bounds := picture.Bounds()
	width, height := max(int(float64(bounds.Dx())*scale), 1), max(int(float64(bounds.Dy())*scale), 1)
	smaller := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		top, bottom := bounds.Min.Y+y*bounds.Dy()/height, bounds.Min.Y+(y+1)*bounds.Dy()/height
		for x := range width {
			left, right := bounds.Min.X+x*bounds.Dx()/width, bounds.Min.X+(x+1)*bounds.Dx()/width

			var sums [4]uint64
			for row := top; row < bottom; row++ {
				for column := left; column < right; column++ {
					// The channels come premultiplied by the transparency, so
					// averaging them weighs it in.
					red, green, blue, alpha := picture.At(column, row).RGBA()
					sums[0] += uint64(red)
					sums[1] += uint64(green)
					sums[2] += uint64(blue)
					sums[3] += uint64(alpha)
				}
			}

			count := uint64(max((bottom-top)*(right-left), 1))
			offset := smaller.PixOffset(x, y)
			for channel, sum := range sums {
				smaller.Pix[offset+channel] = uint8((sum / count) >> 8)
			}
		}
	}

	return smaller
}

// Resolve finds the image file a script path names. Like the game, it tries
// the path as written, then with each other image extension, and ignores a
// leading slash.
func Resolve(scriptPath string, lookup func(rel string) (path string, ok bool)) (path string, ok bool) {
	scriptPath = strings.TrimPrefix(scriptPath, "/")
	if path, ok = lookup(scriptPath); ok {
		return path, true
	}

	extension := filepath.Ext(scriptPath)
	stem := strings.TrimSuffix(scriptPath, extension)

	for _, ext := range extensions {
		if strings.EqualFold(ext, extension) {
			continue
		}

		if path, ok = lookup(stem + ext); ok {
			return path, true
		}
	}

	return "", false
}

// IsImage reports whether a script path has an image extension.
func IsImage(scriptPath string) bool {
	return slices.ContainsFunc(extensions, func(extension string) bool {
		return strings.EqualFold(filepath.Ext(scriptPath), extension)
	})
}
