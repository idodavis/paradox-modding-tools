// Package texture reads the images a game ships and writes pictures as DDS files. It reads an
// image's header without its pixels, decodes one mip level of it or one frame of a sheet, scales a
// picture down, and finds the image file that a path written in script names.
//
// An image's format is told from its bytes, whatever its extension:
//
//   - A DDS is what dds-go reads as one. dds-go reads its headers and decodes its mip levels, in
//     every format it decodes: BC1 to BC7, the uncompressed formats and the float ones.
//   - A PNG and a JPEG are what Go's image package reads as one. A PNG is decoded, and a JPEG is
//     read for its header alone.
//   - Any other bytes are a TGA where their first 18 bytes are a TGA header of true color or gray,
//     raw or run-length encoded, of 8 to 32 bits a pixel, with a size. pdx-asset-go decodes it.
//
// A DDS whose pixels only bit masks describe, as one of 24 bits a pixel, has no DXGI format, so
// its header names none. A DDS's header gives the mip levels it claims, which its file may not
// hold whole: Decode and DecodeFitting read the levels it holds.
//
// Resolve tries a path as script writes it, then with each other extension the game accepts,
// .dds, .png and .tga in that order, and ignores a leading slash.
//
// # Robustness
//
// Decode and EncodeDDS refuse a picture past 16,384 pixels on a side, which is Direct3D's limit.
// Decode refuses a level the file does not hold, a JPEG, a DDS format dds-go does not decode, with
// an error that names the format, and bytes that end before the last pixel. ReadHeader and Decode
// refuse a TGA of palette indices, which pdx-asset-go does not read, and bytes that are no DDS,
// TGA, PNG or JPEG.
package texture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // registers JPEG with image.DecodeConfig
	"image/png"
	"io"
	"os"
	"path"
	"strings"

	dds "github.com/kaiser-chris/dds-go"
	pdxtexture "github.com/kaiser-chris/pdx-asset-go/texture"
)

var errNotImage = errors.New("not a DDS, TGA, PNG or JPEG")

// An ImageFormat is what an image file is, as its bytes tell.
type ImageFormat string

// The image formats a header is read of.
const (
	ImageFormatDDS  ImageFormat = "dds"
	ImageFormatPNG  ImageFormat = "png"
	ImageFormatJPEG ImageFormat = "jpeg"
	ImageFormatTGA  ImageFormat = "tga"
)

// An ImageHeader is what an image file says of itself before its pixels.
type ImageHeader struct {
	Format ImageFormat `json:"format"`

	Width  int `json:"width"`
	Height int `json:"height"`

	// Mipmaps is the number of mip levels a DDS's header claims, and 1 for any other image.
	Mipmaps int `json:"mipmaps"`

	// PixelFormat and DXGI are a DDS's DXGI format by name and by number, as BC7_UNORM and 98.
	// Both are empty for any other image, and for a DDS that only bit masks describe.
	PixelFormat string `json:"pixelFormat"`
	DXGI        uint32 `json:"dxgi"`

	Bytes int64 `json:"bytes"` // the file's size
}

// ReadHeader reads an image file's header without its pixels.
func ReadHeader(path string) (ImageHeader, error) {
	file, err := os.Open(path)
	if err != nil {
		return ImageHeader{}, err
	}
	// The file is only read, so closing it can lose nothing.
	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return ImageHeader{}, err
	}

	header, err := decodeHeader(file)
	if err != nil {
		return ImageHeader{}, fmt.Errorf("%s: %w", path, err)
	}
	header.Bytes = stat.Size()

	return header, nil
}

// Decode decodes one mip level of an image, level 0 being the full size.
func Decode(content []byte, mipLevel int) (image.Image, error) {
	header, file, err := openImage(content)
	if err != nil {
		return nil, err
	}

	return decodeMipLevel(content, header, file, mipLevel)
}

// DecodeFitting decodes an image no larger than a picture whose longer side is the given number
// of pixels needs: the smallest mip level that large, shrunk to that size. An image smaller than
// that is decoded whole.
func DecodeFitting(content []byte, side int) (image.Image, error) {
	header, file, err := openImage(content)
	if err != nil {
		return nil, err
	}

	longer, mipLevel := max(header.Width, header.Height), 0
	for mipLevel+1 < header.Mipmaps && longer>>(mipLevel+1) >= side {
		mipLevel++
	}

	picture, err := decodeMipLevel(content, header, file, mipLevel)
	if err != nil {
		return nil, err
	}

	bounds := picture.Bounds()
	if decoded := max(bounds.Dx(), bounds.Dy()); decoded > side {
		return Shrink(picture, float64(side)/float64(decoded)), nil
	}

	return picture, nil
}

// DecodeFrame decodes one frame of a sheet, an image of several pictures of the given size in
// pixels. The frames are counted from 1, across and then down, as a GUI file's frame counts them.
// A number below 1 is the first and one past the end the last. An image that holds no frame of that
// size is returned whole, as the game draws it.
func DecodeFrame(content []byte, size image.Point, frame int) (image.Image, error) {
	sheet, err := Decode(content, 0)
	if err != nil {
		return nil, err
	}

	whole := sheet.Bounds()
	if size.X < 1 || size.Y < 1 || size.X > whole.Dx() || size.Y > whole.Dy() {
		return sheet, nil
	}

	columns, rows := whole.Dx()/size.X, whole.Dy()/size.Y
	position := min(max(frame, 1), columns*rows) - 1
	start := whole.Min.Add(image.Pt(position%columns*size.X, position/columns*size.Y))
	picture := image.NewNRGBA(image.Rectangle{Max: size})
	draw.Draw(picture, picture.Bounds(), sheet, start, draw.Src)

	return picture, nil
}

// EncodeDDS writes a picture as a DDS in a DXGI format, 0 meaning R8G8B8A8_UNORM. With mipmaps,
// every level down to one pixel is written.
func EncodeDDS(picture image.Image, dxgi uint32, mipmaps bool) ([]byte, error) {
	size := picture.Bounds().Size()
	if err := verifySides(size.X, size.Y); err != nil {
		return nil, err
	}

	options := &dds.EncodeOptions{Format: dds.Format(dxgi), Quality: dds.QualityDefault}
	if mipmaps {
		options.MipLevels = dds.AllMipLevels
	}

	var content bytes.Buffer
	if err := dds.Encode(&content, picture, options); err != nil {
		return nil, err
	}

	return content.Bytes(), nil
}

// Shrink returns a copy of a picture with each side multiplied by a scale under 1, each side at
// least one pixel. Each pixel of the copy is the average of the pixels it covers.
func Shrink(picture image.Image, scale float64) image.Image {
	bounds := picture.Bounds()
	width, height := max(int(float64(bounds.Dx())*scale), 1), max(int(float64(bounds.Dy())*scale), 1)
	smaller := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		top, bottom := bounds.Min.Y+y*bounds.Dy()/height, bounds.Min.Y+(y+1)*bounds.Dy()/height
		for x := range width {
			left, right := bounds.Min.X+x*bounds.Dx()/width, bounds.Min.X+(x+1)*bounds.Dx()/width

			var sums [4]uint64
			for pixelY := top; pixelY < bottom; pixelY++ {
				for pixelX := left; pixelX < right; pixelX++ {
					// The channels come premultiplied by the transparency, so averaging them
					// weighs it in.
					red, green, blue, alpha := picture.At(pixelX, pixelY).RGBA()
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

// imageExtensions are the extensions the game accepts for an image, in the order Resolve tries
// them.
var imageExtensions = []string{".dds", ".png", ".tga"}

// Resolve returns the image file a script path names, as the lookup finds a relative path, and
// whether one is found.
func Resolve(scriptPath string, lookup func(relativePath string) (path string, ok bool)) (string, bool) {
	scriptPath = strings.TrimPrefix(scriptPath, "/")
	if found, ok := lookup(scriptPath); ok {
		return found, true
	}

	extension := path.Ext(scriptPath)
	stem := strings.TrimSuffix(scriptPath, extension)

	for _, imageExtension := range imageExtensions {
		if strings.EqualFold(imageExtension, extension) {
			continue
		}

		if found, ok := lookup(stem + imageExtension); ok {
			return found, true
		}
	}

	return "", false
}

// openImage returns what decoding an image needs: its header, and for a DDS its file, parsed once.
// A DDS's header then gives the mip levels its file holds, not those it claims.
func openImage(content []byte) (ImageHeader, *dds.File, error) {
	header, err := decodeHeader(bytes.NewReader(content))
	if err != nil {
		return ImageHeader{}, nil, err
	}

	if err := verifySides(header.Width, header.Height); err != nil {
		return ImageHeader{}, nil, err
	}

	if header.Format != ImageFormatDDS {
		return header, nil, nil
	}

	file, err := dds.Parse(content)
	if err != nil {
		return ImageHeader{}, nil, err
	}
	header.Mipmaps = file.MipLevels

	return header, file, nil
}

// decodeHeader decodes the header of the image at the reader's start. dds-go and Go's image
// package each tell their own formats from the bytes, and what neither knows is read as a TGA.
func decodeHeader(reader io.ReadSeeker) (ImageHeader, error) {
	file, err := dds.ReadHeader(reader)
	if err == nil {
		return makeDDSHeader(file), nil
	}
	if !errors.Is(err, dds.ErrNotDDS) {
		return ImageHeader{}, err
	}

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return ImageHeader{}, err
	}

	config, formatName, err := image.DecodeConfig(reader)
	format := ImageFormat(formatName)

	switch {
	case errors.Is(err, image.ErrFormat):
		if _, err := reader.Seek(0, io.SeekStart); err != nil {
			return ImageHeader{}, err
		}

		return decodeTGAHeader(reader)

	case err != nil:
		return ImageHeader{}, err

	// Another package of the program may register more formats with Go's image package.
	case format != ImageFormatPNG && format != ImageFormatJPEG:
		return ImageHeader{}, errNotImage
	}

	return ImageHeader{Format: format, Width: config.Width, Height: config.Height, Mipmaps: 1}, nil
}

func makeDDSHeader(file *dds.File) ImageHeader {
	header := ImageHeader{Format: ImageFormatDDS, Width: file.Width, Height: file.Height, Mipmaps: file.MipLevels}
	if !file.Masked() {
		header.PixelFormat, header.DXGI = file.Format.String(), uint32(file.Format)
	}

	return header
}

// decodeTGAHeader decodes a TGA header. A TGA has no magic bytes, so other bytes count as one only
// where they make a header pdx-asset-go reads.
func decodeTGAHeader(reader io.Reader) (ImageHeader, error) {
	const headerSize = 18

	head := make([]byte, headerSize)
	_, err := io.ReadFull(reader, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ImageHeader{}, errNotImage
	}
	if err != nil {
		return ImageHeader{}, err
	}

	// TGA's image types: true color and gray, raw or run-length encoded, which pdx-asset-go reads,
	// and palette indices, raw or run-length encoded, which it does not.
	colorMapped, imageType, depth := head[1], head[2], head[16]
	width, height := int(head[12])|int(head[13])<<8, int(head[14])|int(head[15])<<8

	switch {
	case colorMapped == 1 && (imageType == 1 || imageType == 9):
		return ImageHeader{}, errors.New("a TGA of palette indices, which PMT does not read")

	case colorMapped != 0,
		imageType != 2 && imageType != 3 && imageType != 10 && imageType != 11,
		depth != 8 && depth != 16 && depth != 24 && depth != 32,
		width == 0 || height == 0:
		return ImageHeader{}, errNotImage
	}

	return ImageHeader{Format: ImageFormatTGA, Width: width, Height: height, Mipmaps: 1}, nil
}

// verifySides refuses a picture past Direct3D's limit on a side.
func verifySides(width, height int) error {
	const sideLimit = 16384

	if width > sideLimit || height > sideLimit {
		return fmt.Errorf("%d by %d pixels is past the %d limit on a side", width, height, sideLimit)
	}

	return nil
}

// decodeMipLevel decodes one mip level of an image openImage opened. Of a DDS it decodes the first
// image: of a cubemap, its first face.
func decodeMipLevel(content []byte, header ImageHeader, file *dds.File, mipLevel int) (image.Image, error) {
	if mipLevel < 0 || mipLevel >= header.Mipmaps {
		return nil, fmt.Errorf("the image has %d levels, so no level %d", header.Mipmaps, mipLevel)
	}

	switch header.Format {
	case ImageFormatDDS:
		return file.Decode(0, mipLevel)
	case ImageFormatTGA:
		return decodeTGA(content)
	case ImageFormatPNG:
		return png.Decode(bytes.NewReader(content))
	}

	return nil, errors.New("a JPEG is read for its header alone")
}

func decodeTGA(content []byte) (image.Image, error) {
	pixels, err := pdxtexture.DecodeTGA(content)
	if err != nil {
		return nil, err
	}

	// The pixels are non-premultiplied RGBA, top row first, which is image.NRGBA's layout.
	bounds := image.Rect(0, 0, pixels.Width, pixels.Height)

	return &image.NRGBA{Pix: pixels.Data, Stride: 4 * pixels.Width, Rect: bounds}, nil
}
