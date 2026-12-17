package visual

import (
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
)

func TestService_DescribeDDS(t *testing.T) {
	const (
		folder     = "gfx/interface"
		bc3, bc7   = 77, 98
		bc1Srgb    = 72
		firstDXGI  = 87
		ownFormats = 4
	)

	// The settings of the DDS files that are there before, each made from a picture.
	tests := []struct {
		name        string
		own         map[string]DDSSettings
		vanilla     map[string]DDSSettings
		want        DDSSettings
		wantMatched int
		wantFormats int
	}{
		{name: "nothing_replaced", want: DDSSettings{DXGI: firstDXGI}, wantFormats: ownFormats},
		{
			name: "own_replaced", own: map[string]DDSSettings{"a": {DXGI: bc3, HasMipmaps: true}, "b": {DXGI: bc3, HasMipmaps: true}},
			want: DDSSettings{DXGI: bc3, HasMipmaps: true}, wantMatched: 2, wantFormats: ownFormats,
		},
		{
			name: "game_s_replaced", own: map[string]DDSSettings{"a": {DXGI: bc1Srgb}}, vanilla: map[string]DDSSettings{"b": {DXGI: bc1Srgb}},
			want: DDSSettings{DXGI: bc1Srgb}, wantMatched: 2, wantFormats: ownFormats + 1,
		},
		{
			name: "replaced_disagree", own: map[string]DDSSettings{"a": {DXGI: bc3}, "b": {DXGI: bc7}},
			want: DDSSettings{DXGI: firstDXGI}, wantFormats: ownFormats,
		},
		{
			name: "one_is_new", own: map[string]DDSSettings{"a": {DXGI: bc3}},
			want: DDSSettings{DXGI: firstDXGI}, wantFormats: ownFormats,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			picture := makePNG(t)
			vanilla := map[string]string{}
			for name, settings := range test.vanilla {
				vanilla[folder+"/"+name+".dds"] = makeDDS(t, picture, settings)
			}
			mod := map[string]string{folder + "/a.png": picture, folder + "/b.png": picture, folder + "/note.txt": ""}
			for name, settings := range test.own {
				mod[folder+"/"+name+".dds"] = makeDDS(t, picture, settings)
			}

			service, _, modFolder := makeService(t, vanilla, mod)
			plan, err := service.DescribeDDS(files.Join(modFolder, folder))
			if err != nil {
				t.Fatalf("DescribeDDS() returned an error: %v", err)
			}

			if len(plan.Pictures) != 2 || plan.Pictures[0].NewPath != files.Join(modFolder, folder+"/a.dds") {
				t.Fatalf("DescribeDDS() gives the pictures %+v, want a.png and b.png", plan.Pictures)
			}
			if plan.DDSSettings != test.want || plan.MatchedCount != test.wantMatched || len(plan.Formats) != test.wantFormats {
				t.Errorf("DescribeDDS() = the settings %+v of %d files and %d formats, want %+v of %d and %d",
					plan.DDSSettings, plan.MatchedCount, len(plan.Formats), test.want, test.wantMatched, test.wantFormats)
			}
		})
	}
}

func TestService_WriteDDS(t *testing.T) {
	service, gameFolder, modFolder := makeService(t, map[string]string{"gfx/d.png": makePNG(t)}, map[string]string{
		"gfx/a.png": makePNG(t), "gfx/b.png": "no picture", "gfx/c.png": makePNG(t),
	})
	first, broken, last := files.Join(modFolder, "gfx/a.png"), files.Join(modFolder, "gfx/b.png"), files.Join(modFolder, "gfx/c.png")

	written, err := service.WriteDDS([]string{first, broken, last}, DDSSettings{DXGI: 98, HasMipmaps: true})
	if want := []string{files.Join(modFolder, "gfx/a.dds")}; err == nil || !slices.Equal(written, want) {
		t.Errorf("WriteDDS() of a broken picture after a whole one = %q, %v, want %q and an error", written, err, want)
	}
	if files.IsFile(files.Join(modFolder, "gfx/c.dds")) {
		t.Error("WriteDDS() saved the picture after the broken one")
	}

	header, err := service.ReadImage(files.Join(modFolder, "gfx/a.dds"))
	if err != nil || header.DXGI != 98 || header.Mipmaps != 4 || header.Width != 8 {
		t.Errorf("ReadImage() of what WriteDDS() saved = %+v, %v, want format 98, 4 mip levels and 8 pixels across", header, err)
	}

	if written, err := service.WriteDDS([]string{files.Join(gameFolder, "gfx/d.png")}, DDSSettings{DXGI: 98}); err == nil {
		t.Errorf("WriteDDS() of the game's picture = %q, want an error", written)
	}
}

func TestService_WritePNG(t *testing.T) {
	service := NewService(nil)
	path := filepath.Join(t.TempDir(), "coat.png")

	if err := service.WritePNG(path, []byte("no picture")); err == nil || files.IsFile(path) {
		t.Errorf("WritePNG() of what is no PNG returned the error %v, want one and no file", err)
	}
	if err := service.WritePNG(path, []byte(makePNG(t))); err != nil || !files.IsFile(path) {
		t.Errorf("WritePNG() returned the error %v, want the file", err)
	}
}

// makeDDS returns the content of a PNG as a DDS.
func makeDDS(t *testing.T, picture string, settings DDSSettings) string {
	t.Helper()

	encoded, err := encodeDDS([]byte(picture), settings)
	if err != nil {
		t.Fatalf("encode a DDS with %+v: %v", settings, err)
	}

	return string(encoded)
}
