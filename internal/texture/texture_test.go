package texture

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	dds "github.com/kaiser-chris/dds-go"
)

var (
	opaqueRed  = color.NRGBA{R: 255, A: 255}
	opaqueBlue = color.NRGBA{B: 255, A: 255}
)

func TestReadHeader(t *testing.T) {
	maskedDDS := &dds.EncodeOptions{PixelFormat: dds.PixelFormat{
		Size: 32, Flags: dds.PixelRGB, RGBBitCount: 24, RBitMask: 0xff0000, GBitMask: 0xff00, BBitMask: 0xff,
	}}

	tests := []struct {
		name    string
		content []byte
		want    ImageHeader
	}{
		{
			name:    "dds_bc1",
			content: encodeDDS(t, makePicture(4, 4, opaqueRed), uint32(dds.BC1Unorm), false),
			want:    ImageHeader{Format: ImageFormatDDS, Width: 4, Height: 4, Mipmaps: 1, PixelFormat: "BC1_UNORM", DXGI: 71},
		},
		{
			name:    "dds_of_dxgi_0",
			content: encodeDDS(t, makePicture(4, 4, opaqueRed), 0, false),
			want:    ImageHeader{Format: ImageFormatDDS, Width: 4, Height: 4, Mipmaps: 1, PixelFormat: "R8G8B8A8_UNORM", DXGI: 28},
		},
		{
			name:    "dds_bc3_with_mipmaps",
			content: encodeDDS(t, makePicture(8, 4, opaqueRed), uint32(dds.BC3Unorm), true),
			want:    ImageHeader{Format: ImageFormatDDS, Width: 8, Height: 4, Mipmaps: 4, PixelFormat: "BC3_UNORM", DXGI: 77},
		},
		{
			name:    "dds_of_bit_masks",
			content: encodeWithOptions(t, makePicture(4, 2, opaqueRed), maskedDDS),
			want:    ImageHeader{Format: ImageFormatDDS, Width: 4, Height: 2, Mipmaps: 1},
		},
		{
			name:    "png",
			content: encodePNG(t, makePicture(2, 3, opaqueRed)),
			want:    ImageHeader{Format: ImageFormatPNG, Width: 2, Height: 3, Mipmaps: 1},
		},
		{
			name:    "jpeg",
			content: encodeJPEG(t, makePicture(3, 2, opaqueRed)),
			want:    ImageHeader{Format: ImageFormatJPEG, Width: 3, Height: 2, Mipmaps: 1},
		},
		{
			name:    "tga",
			content: makeTGA(0, 2, 32, 2, 1, []byte{0, 0, 255, 255, 255, 0, 0, 128}),
			want:    ImageHeader{Format: ImageFormatTGA, Width: 2, Height: 1, Mipmaps: 1},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Every image is written as a .dds, since the format is told from the bytes.
			path := writeImage(t, test.content)
			test.want.Bytes = int64(len(test.content))

			got, err := ReadHeader(path)
			if err != nil {
				t.Fatalf("ReadHeader() returned an error: %v", err)
			}
			if got != test.want {
				t.Errorf("ReadHeader() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReadHeaderRefused(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
	}{
		{name: "empty", content: nil},
		{name: "dds_cut_short", content: encodeDDS(t, makePicture(4, 4, opaqueRed), 0, false)[:100]},
		{name: "png_cut_short", content: encodePNG(t, makePicture(4, 4, opaqueRed))[:12]},
		{name: "tga_of_palette_indices", content: makeTGA(1, 1, 8, 1, 1, []byte{0})},
		{name: "tga_of_no_size", content: makeTGA(0, 2, 32, 0, 1, nil)},
		{name: "text", content: []byte("namespace = example_events\nexample_events.1 = {}\n")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got, err := ReadHeader(writeImage(t, test.content)); err == nil {
				t.Errorf("ReadHeader() = %+v, want an error", got)
			}
		})
	}
}

func TestReadHeaderMissingFile(t *testing.T) {
	if got, err := ReadHeader(filepath.Join(t.TempDir(), "missing.dds")); err == nil {
		t.Errorf("ReadHeader() of a missing file = %+v, want an error", got)
	}
}

func TestDecode(t *testing.T) {
	picture := makePicture(2, 2, opaqueRed)
	picture.SetNRGBA(1, 0, opaqueBlue)
	picture.SetNRGBA(0, 1, color.NRGBA{G: 255, A: 128})

	tests := []struct {
		name     string
		content  []byte
		mipLevel int
		want     *image.NRGBA
	}{
		{name: "png", content: encodePNG(t, picture), want: picture},
		{
			name:    "dds_b8g8r8a8",
			content: encodeDDS(t, picture, uint32(dds.B8G8R8A8Unorm), false),
			want:    picture,
		},
		{
			name:     "dds_second_mip_level",
			content:  encodeDDS(t, makePicture(4, 4, opaqueBlue), uint32(dds.B8G8R8A8Unorm), true),
			mipLevel: 1,
			want:     makePicture(2, 2, opaqueBlue),
		},
		{
			// TGA keeps its channels in blue, green, red order.
			name:    "tga",
			content: makeTGA(0, 2, 32, 2, 1, []byte{0, 0, 255, 255, 255, 0, 0, 128}),
			want:    &image.NRGBA{Pix: []byte{255, 0, 0, 255, 0, 0, 255, 128}, Stride: 8, Rect: image.Rect(0, 0, 2, 1)},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decoded, err := Decode(test.content, test.mipLevel)
			if err != nil {
				t.Fatalf("Decode(%d) returned an error: %v", test.mipLevel, err)
			}

			got := toNRGBA(decoded)
			if got.Rect != test.want.Rect || !slices.Equal(got.Pix, test.want.Pix) {
				t.Errorf("Decode(%d) = %v %v, want %v %v", test.mipLevel, got.Rect, got.Pix, test.want.Rect, test.want.Pix)
			}
		})
	}
}

func TestDecodeRefused(t *testing.T) {
	oneLevel := encodeDDS(t, makePicture(4, 4, opaqueRed), 0, false)

	tests := []struct {
		name     string
		content  []byte
		mipLevel int
	}{
		{name: "mip_level_the_dds_lacks", content: oneLevel, mipLevel: 1},
		{name: "negative_mip_level", content: oneLevel, mipLevel: -1},
		{name: "jpeg", content: encodeJPEG(t, makePicture(2, 2, opaqueRed))},
		{name: "tga_of_palette_indices", content: makeTGA(1, 1, 8, 1, 1, []byte{0})},
		{name: "png_past_the_side_limit", content: encodePNG(t, makePicture(16385, 1, opaqueRed))},
		{name: "text", content: []byte("l_english:\n example:0 \"Example\"\n")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Decode(test.content, test.mipLevel); err == nil {
				t.Errorf("Decode(%d) returned no error, want one", test.mipLevel)
			}
		})
	}
}

func TestDecodeFitting(t *testing.T) {
	withMipmaps := encodeDDS(t, makePicture(8, 8, opaqueRed), uint32(dds.B8G8R8A8Unorm), true)

	tests := []struct {
		name    string
		content []byte
		side    int
		want    image.Point
	}{
		{name: "dds_mip_level_of_the_side", content: withMipmaps, side: 2, want: image.Pt(2, 2)},
		{name: "dds_mip_level_above_the_side_shrunk", content: withMipmaps, side: 3, want: image.Pt(3, 3)},
		{
			name:    "dds_holding_fewer_mip_levels_than_its_header_claims",
			content: setMipLevelCount(encodeDDS(t, makePicture(8, 8, opaqueRed), uint32(dds.B8G8R8A8Unorm), false), 4),
			side:    2,
			want:    image.Pt(2, 2),
		},
		{name: "png_shrunk", content: encodePNG(t, makePicture(4, 2, opaqueRed)), side: 2, want: image.Pt(2, 1)},
		{name: "png_smaller_than_the_side", content: encodePNG(t, makePicture(2, 2, opaqueRed)), side: 8, want: image.Pt(2, 2)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			picture, err := DecodeFitting(test.content, test.side)
			if err != nil {
				t.Fatalf("DecodeFitting(%d) returned an error: %v", test.side, err)
			}
			if got := picture.Bounds().Size(); got != test.want {
				t.Errorf("DecodeFitting(%d) is %v, want %v", test.side, got, test.want)
			}
		})
	}
}

func TestDecodeFrame(t *testing.T) {
	// A sheet of three columns and two rows, each pixel of which is red by its frame.
	sheet := image.NewNRGBA(image.Rect(0, 0, 6, 4))
	for y := range 4 {
		for x := range 6 {
			sheet.SetNRGBA(x, y, color.NRGBA{R: uint8(y/2*3 + x/2 + 1), A: 255})
		}
	}

	tests := []struct {
		size     image.Point
		frame    int
		want     uint8
		wantSize image.Point
	}{
		{size: image.Pt(2, 2), frame: 1, want: 1, wantSize: image.Pt(2, 2)},
		{size: image.Pt(2, 2), frame: 5, want: 5, wantSize: image.Pt(2, 2)},
		{size: image.Pt(2, 2), frame: 0, want: 1, wantSize: image.Pt(2, 2)},
		{size: image.Pt(2, 2), frame: 9, want: 6, wantSize: image.Pt(2, 2)},
		{size: image.Pt(2, 4), frame: 3, want: 3, wantSize: image.Pt(2, 4)},
		{size: image.Pt(8, 8), frame: 2, want: 1, wantSize: image.Pt(6, 4)},
		{size: image.Pt(0, 2), frame: 2, want: 1, wantSize: image.Pt(6, 4)},
	}

	for _, test := range tests {
		picture, err := DecodeFrame(encodePNG(t, sheet), test.size, test.frame)
		if err != nil {
			t.Fatalf("DecodeFrame(%v, %d) returned an error: %v", test.size, test.frame, err)
		}

		got, gotSize := toNRGBA(picture).NRGBAAt(0, 0).R, picture.Bounds().Size()
		if got != test.want || gotSize != test.wantSize {
			t.Errorf("DecodeFrame(%v, %d) is frame %d of size %v, want %d of %v",
				test.size, test.frame, got, gotSize, test.want, test.wantSize)
		}
	}
}

func TestEncodeDDSPastSideLimit(t *testing.T) {
	if _, err := EncodeDDS(makePicture(16385, 1, opaqueRed), 0, false); err == nil {
		t.Error("EncodeDDS() of a picture 16,385 pixels wide returned no error, want one")
	}
}

func TestShrink(t *testing.T) {
	// Gray pixels, two rows of four, whose averages are whole numbers.
	picture := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for i, gray := range []uint8{0, 40, 80, 120, 20, 60, 100, 140} {
		picture.SetNRGBA(i%4, i/4, color.NRGBA{R: gray, G: gray, B: gray, A: 255})
	}

	tests := []struct {
		scale float64
		want  []uint8
	}{
		{scale: 0.5, want: []uint8{30, 30, 30, 255, 110, 110, 110, 255}},
		{scale: 0.1, want: []uint8{70, 70, 70, 255}},
	}

	for _, test := range tests {
		got := toNRGBA(Shrink(picture, test.scale))
		if !slices.Equal(got.Pix, test.want) {
			t.Errorf("Shrink(%v) = %v %v, want %v", test.scale, got.Rect, got.Pix, test.want)
		}
	}
}

func TestResolve(t *testing.T) {
	gameFiles := []string{"gfx/a.dds", "gfx/b.png", "gfx/b.tga", "gfx/c.tga", "d.dds"}
	lookup := func(relativePath string) (string, bool) {
		return "/game/" + relativePath, slices.Contains(gameFiles, strings.ToLower(relativePath))
	}

	tests := []struct {
		scriptPath string
		want       string
	}{
		{scriptPath: "gfx/a.dds", want: "/game/gfx/a.dds"},
		{scriptPath: "/gfx/a.dds", want: "/game/gfx/a.dds"},
		{scriptPath: "gfx/b.dds", want: "/game/gfx/b.png"},
		{scriptPath: "gfx/b.tga", want: "/game/gfx/b.tga"},
		{scriptPath: "gfx/b.jpg", want: "/game/gfx/b.png"},
		{scriptPath: "gfx/c", want: "/game/gfx/c.tga"},
		{scriptPath: "gfx/c.dds", want: "/game/gfx/c.tga"},
		{scriptPath: "d.DDS", want: "/game/d.DDS"},
		{scriptPath: "d.png", want: "/game/d.dds"},
		{scriptPath: "gfx/e.dds", want: ""},
	}

	for _, test := range tests {
		got, ok := Resolve(test.scriptPath, lookup)
		if got != test.want || ok != (test.want != "") {
			t.Errorf("Resolve(%q) = %q, %v, want %q", test.scriptPath, got, ok, test.want)
		}
	}
}

func makePicture(width, height int, pixel color.NRGBA) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(picture, picture.Rect, image.NewUniform(pixel), image.Point{}, draw.Src)

	return picture
}

// makeTGA returns a TGA of its header's facts and its pixels as written, bottom row first.
func makeTGA(colorMapped, imageType, depth byte, width, height int, pixels []byte) []byte {
	header := []byte{
		0, colorMapped, imageType, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		byte(width), byte(width >> 8), byte(height), byte(height >> 8), depth, 0,
	}

	return append(header, pixels...)
}

func encodeDDS(t *testing.T, picture image.Image, dxgi uint32, mipmaps bool) []byte {
	t.Helper()

	content, err := EncodeDDS(picture, dxgi, mipmaps)
	if err != nil {
		t.Fatalf("encoding a DDS of DXGI format %d: %v", dxgi, err)
	}

	return content
}

// setMipLevelCount returns a copy of a DDS whose header gives another count of mip levels.
func setMipLevelCount(content []byte, count uint32) []byte {
	const countOffset = 28

	written := slices.Clone(content)
	binary.LittleEndian.PutUint32(written[countOffset:], count)

	return written
}

func encodeWithOptions(t *testing.T, picture image.Image, options *dds.EncodeOptions) []byte {
	t.Helper()

	var content bytes.Buffer
	if err := dds.Encode(&content, picture, options); err != nil {
		t.Fatalf("encoding a DDS of a pixel format: %v", err)
	}

	return content.Bytes()
}

func encodePNG(t *testing.T, picture image.Image) []byte {
	t.Helper()

	var content bytes.Buffer
	if err := png.Encode(&content, picture); err != nil {
		t.Fatalf("encoding a PNG: %v", err)
	}

	return content.Bytes()
}

func encodeJPEG(t *testing.T, picture image.Image) []byte {
	t.Helper()

	var content bytes.Buffer
	if err := jpeg.Encode(&content, picture, nil); err != nil {
		t.Fatalf("encoding a JPEG: %v", err)
	}

	return content.Bytes()
}

func writeImage(t *testing.T, content []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "image.dds")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("writing an image: %v", err)
	}

	return path
}

func toNRGBA(picture image.Image) *image.NRGBA {
	converted := image.NewNRGBA(image.Rectangle{Max: picture.Bounds().Size()})
	draw.Draw(converted, converted.Rect, picture, picture.Bounds().Min, draw.Src)

	return converted
}
