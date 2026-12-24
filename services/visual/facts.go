package visual

import (
	"sync"

	"go.yaml.in/yaml/v4"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
)

// gameFacts are the sections of facts that say how one game's pictures are made.
type gameFacts struct {
	Coats      coatFacts
	DDSFormats []DDSFormat `yaml:"dds_formats"`

	// The other sections are those of other packages.
	Game, Schema yaml.Node
}

// coatFacts say how a game draws a coat of arms, and what PMT writes in a new one.
type coatFacts struct {
	AtlasesFile  string   `yaml:"atlases_file"`
	ColorKeys    []string `yaml:"color_keys"`
	MaskChannels []string `yaml:"mask_channels"`
	NewFields    []string `yaml:"new_fields"`
	Layers       map[LayerRole]*layerFacts

	// Shading is nil for a game that shades no coat. Its texture is the one script names.
	Shading *Shading
	Frames  []frameFacts
}

// isLayer reports whether a statement writes a layer.
func (c *coatFacts) isLayer(statement *jomini.Statement) bool {
	return c.Layers[LayerRole(statement.Key())] != nil
}

// layerFacts say how a game draws the layers of one role, and what PMT writes in a new one.
type layerFacts struct {
	TextureFolder string `yaml:"texture_folder"`

	// BaseColor and the color of each blend are keys of a coat's colors.
	BaseColor string `yaml:"base_color"`
	Blends    []struct{ Channel, Color string }

	Overlay      *ChannelStrength
	AlphaChannel string `yaml:"alpha_channel"`

	Instance instanceFacts

	NewTexture  string   `yaml:"new_texture"`
	NewFields   []string `yaml:"new_fields"`
	NewInstance string   `yaml:"new_instance"`
}

// instanceFacts are the instance a game draws where a layer writes none, and what it reads for a
// key that an instance leaves out.
type instanceFacts struct {
	PositionKey string `yaml:"position_key"`
	Position    [2]float64
	Scale       [2]float64
	Depth       float64
}

// frameFacts are a frame of a game's coat designer. Where a define names it, its value stands at %s
// in the mask's path.
type frameFacts struct{ Label, Define, Mask string }

// lookupFacts returns the facts of a game PMT supports.
func lookupFacts(id install.ID) *gameFacts { return decodeFacts()[id] }

// decodeFacts returns the facts of each game, decoded at the first call. The files are part of the
// app, so one that cannot be decoded is a fault of the build.
var decodeFacts = sync.OnceValue(func() map[install.ID]*gameFacts {
	decoded := map[install.ID]*gameFacts{}
	for _, game := range install.ListGames() {
		decoded[game.ID] = &gameFacts{}
		if err := facts.Decode(decoded[game.ID], "pmt.yaml", "shared.yaml", string(game.ID)+".yaml"); err != nil {
			panic(err)
		}
	}

	return decoded
})
