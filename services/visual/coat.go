package visual

import (
	"cmp"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
)

// A Coat is a coat of arms as the game draws it.
type Coat struct {
	Key  string        `json:"key"`
	Site document.Site `json:"site"`

	// Script is what its block holds, as the game's own coat designer takes it. It is "" for a coat
	// written as another's key.
	Script string `json:"script"`

	// Width and Height are the size the game draws it at, and 0 for the coat of a sub.
	Width  int `json:"width"`
	Height int `json:"height"`

	// Layers are in the order they are written, the pattern first and the subs last. The DrawOrder
	// of each instance says what is drawn over what.
	Layers []Layer `json:"layers"`

	// Shading is nil where the game shades no coat, and for the coat of a sub.
	Shading *Shading `json:"shading"`
}

// A LayerRole is the key script writes a layer under. An emblem has a role of its own for each way
// the game colors one.
type LayerRole string

// The roles Go tells apart. Each other role of a game's facts is an emblem's.
const (
	RolePattern LayerRole = "pattern"
	RoleSub     LayerRole = "sub"
)

// A Layer is one layer of a coat.
type Layer struct {
	Role LayerRole     `json:"role"`
	Site document.Site `json:"site"`

	// BlockSite is the block its properties are written in: the coat's for a pattern, else its own.
	BlockSite document.Site `json:"blockSite"`

	// IsOwn is whether the coat asked for writes it, and not a parent, whose layers are not changed
	// from here.
	IsOwn bool `json:"isOwn"`

	Texture Texture      `json:"texture"`
	Colors  []LayerColor `json:"colors"`

	// Recolor is nil where the texture keeps its own colors, and Mask where the layer shows over
	// the whole coat.
	Recolor *Recolor `json:"recolor"`
	Mask    *Mask    `json:"mask"`

	// PositionKey is the key an instance gives its position by. A pattern fills the coat, so it has
	// none and no instances.
	PositionKey string     `json:"positionKey"`
	Instances   []Instance `json:"instances"`

	// Coat is the coat a sub lays on this one, and nil for every other layer.
	Coat *Coat `json:"coat"`
}

// A Texture is the texture a layer is drawn with.
type Texture struct {
	// Key is the key it is written under.
	Key  string `json:"key"`
	Name string `json:"name"`

	// Path is the path of its image, and "" where the game has none of the name.
	Path string `json:"path"`

	List *List `json:"list"`
}

// A LayerColor is one color of a layer, the coat's where an emblem writes none of its own.
type LayerColor struct {
	Key string `json:"key"`

	// Name is the key of the named color, and "" for one written as numbers.
	Name string `json:"name"`

	// Color is nil where none is written, or one that nothing defines.
	Color *jomini.Color `json:"color"`

	List *List `json:"list"`
}

// A List is the list that a value is drawn from, as the game draws one for each title.
type List struct {
	Key string `json:"key"`

	// Site is where the value is written, which a ListPick names.
	Site document.Site `json:"site"`

	// Options are nil where nothing defines the list. Picked is the one the coat is drawn with.
	Options []string `json:"options"`
	Picked  string   `json:"picked"`
}

// A ListPick is the option to draw a coat with where a value is drawn from a list.
type ListPick struct {
	Site   document.Site `json:"site"`
	Option string        `json:"option"`
}

// A Recolor is how a layer's texture is colored: from its base, each blend in turn lays a color on
// by how strong a channel of the texture is.
type Recolor struct {
	// Base is nil where it begins with nothing.
	Base   *jomini.Color `json:"base"`
	Blends []Blend       `json:"blends"`

	// Overlay is nil where no channel is laid over the result.
	Overlay *ChannelStrength `json:"overlay"`

	// AlphaChannel is the channel that says where the layer is clear, and "" where the blends do.
	AlphaChannel string `json:"alphaChannel"`
}

// A Blend is a color with the channel that says where it is laid.
type Blend struct {
	Channel string        `json:"channel"`
	Color   *jomini.Color `json:"color"`
}

// A ChannelStrength is a channel of a texture with how strongly it is laid on.
type ChannelStrength struct {
	Channel  string  `json:"channel"`
	Strength float64 `json:"strength"`
}

// A Mask is the colors of the coat's pattern that an emblem shows over.
type Mask struct {
	TexturePath string `json:"texturePath"`

	// Numbers are as written, 1 for the pattern's first color. Channels are those of its texture
	// that they stand for, and all of them where no number is written.
	Numbers  []int    `json:"numbers"`
	Channels []string `json:"channels"`
}

// An Instance is one drawing of a layer on the coat.
type Instance struct {
	// Site is nil for the one the game draws where the layer writes none.
	Site *document.Site `json:"site"`

	// Position and Scale are in parts of the coat's size, across and then down. Position is the
	// middle of an emblem and the upper left corner of a sub.
	Position [2]float64 `json:"position"`
	Scale    [2]float64 `json:"scale"`

	// Rotation is in degrees, clockwise.
	Rotation float64 `json:"rotation"`
	Depth    float64 `json:"depth"`

	// DrawOrder is its place among all instances of the coat, 0 for the one drawn first.
	DrawOrder int `json:"drawOrder"`
}

// A Shading is the texture a game lays over every coat for the look of cloth: Overlay over the
// whole, and Grain over how clear each emblem is.
type Shading struct {
	TexturePath string          `json:"texturePath" yaml:"texture"`
	Overlay     ChannelStrength `json:"overlay"`
	Grain       ChannelStrength `json:"grain"`
}

// ResolveCoat returns the coat of a file that a line is in, the one before it where it is between
// two, and the file's first where it is above them all. Each list is drawn with the option picked
// for it, else with its heaviest. A coat of the game is drawn as with no mod. A file with no coat
// is an error.
func (s *Service) ResolveCoat(filePath string, line int, picks []ListPick) (Coat, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return Coat{}, err
	}

	loadOrder := open.LoadOrder
	if root, ok := loadOrder.Mounts.FindRoot(filePath); ok && root.Origin == files.OriginVanilla {
		loadOrder = loadOrder.Filter(nil)
	}

	walked := loadOrder.FindDocument(filePath)
	record, ok := findCoat(walked.Records, line)
	if !ok {
		return Coat{}, fmt.Errorf("%s has no coat of arms", filepath.Base(filePath))
	}

	r := &coatResolver{
		loadOrder: loadOrder, facts: &lookupFacts(open.Game).Coats, picks: picks, site: record.Site,
	}
	coat := Coat{
		Key: record.Reference.Key, Site: record.Site, Script: readScript(walked.Tree, record.Site),
		Layers: r.resolveLayers(loadOrder.Resolve(record)), Shading: r.resolveShading(),
	}
	coat.Width, coat.Height = r.findSize()

	return coat, nil
}

// findCoat returns the last coat among records, and the blocks they hold, that begins at or above a
// line, and the first of them where none does.
func findCoat(records []document.Record, line int) (document.Record, bool) {
	var found document.Record
	hasFound := false
	for _, record := range records {
		defines := record.Reference != nil && record.Reference.Role == document.RoleDefines
		isCoat := defines && record.Reference.Database == loadorder.CoatDatabase
		if !isCoat {
			record, isCoat = findCoat(record.Records, line)
		}

		if isCoat && (!hasFound || record.Site.Range.StartLine <= line) {
			found, hasFound = record, true
		}
	}

	return found, hasFound
}

// readScript returns what the block of a coat holds, and "" for a coat with no block.
func readScript(tree *jomini.Tree, site document.Site) string {
	coat, ok := tree.LookupStatementAt(site.Range)
	if !ok || !tree.Statements[coat].IsBlock() {
		return ""
	}

	inside := strings.TrimPrefix(tree.TextAt(tree.Statements[coat].Block), "{")

	return strings.TrimSpace(strings.TrimSuffix(inside, "}"))
}

// A coatResolver works out the layers of one coat, whose site is where it is written.
type coatResolver struct {
	loadOrder *loadorder.LoadOrder
	facts     *coatFacts
	picks     []ListPick
	site      document.Site
}

// resolveLayers returns the layers of the coat a record was resolved to, or of a sub's. A sub in a
// sub is not drawn.
func (r *coatResolver) resolveLayers(coat document.Record) []Layer {
	var layers []Layer
	colors := r.resolveColors(coat.Records, nil)
	patternPath := ""
	if pattern, ok := findLast(coat.Records, string(RolePattern)); ok {
		layer := r.makeLayer(pattern, coat.Site, colors)
		layer.Texture = r.resolveTexture(RolePattern, pattern)
		patternPath = layer.Texture.Path
		layers = append(layers, layer)
	}

	var subs []Layer
	for _, record := range coat.Records {
		role := LayerRole(record.Key)
		switch {
		case r.facts.Layers[role] == nil || role == RolePattern:
		case role == RoleSub && coat.Site == r.site:
			subs = append(subs, r.resolveSub(record))
		case role != RoleSub:
			layers = append(layers, r.resolveEmblem(record, colors, patternPath))
		}
	}

	layers = append(layers, subs...)
	fillDrawOrder(layers)

	return layers
}

func (r *coatResolver) resolveEmblem(record document.Record, coatColors []LayerColor, patternPath string) Layer {
	const (
		textureKey = "texture"
		maskKey    = "mask"
	)

	layer := r.makeLayer(record, record.Site, r.resolveColors(record.Records, coatColors))
	layer.Texture.Key = textureKey
	if texture, ok := findLast(record.Records, textureKey); ok {
		layer.Texture = r.resolveTexture(layer.Role, texture)
	}
	if mask, ok := findLast(record.Records, maskKey); ok {
		layer.Mask = r.resolveMask(mask, patternPath)
	}

	return layer
}

// resolveSub returns the layer of a sub, whose record holds what its parent gives it.
func (r *coatResolver) resolveSub(record document.Record) Layer {
	const parentKey = "parent"

	parent, _ := findLast(record.Records, parentKey)
	layer := r.makeLayer(record, record.Site, nil)
	layer.Coat = &Coat{Key: parent.Value, Site: record.Site, Layers: r.resolveLayers(record)}

	return layer
}

// makeLayer returns the layer a record writes, all but its texture and its mask.
func (r *coatResolver) makeLayer(record document.Record, blockSite document.Site, colors []LayerColor) Layer {
	layer := Layer{
		Role: LayerRole(record.Key), Site: record.Site, BlockSite: blockSite, Colors: colors,
		IsOwn: record.Site.Path == r.site.Path && isInside(record.Site.Range, r.site.Range),
	}

	facts := r.facts.Layers[layer.Role]
	if layer.PositionKey = facts.Instance.PositionKey; layer.PositionKey != "" {
		layer.Instances = resolveInstances(record.Records, facts.Instance)
	}

	if len(facts.Blends) == 0 {
		return layer
	}

	findColor := func(key string) *jomini.Color {
		position := slices.Index(r.facts.ColorKeys, key)
		if position < 0 {
			return nil
		}

		return colors[position].Color
	}

	layer.Recolor = &Recolor{
		Base: findColor(facts.BaseColor), Overlay: facts.Overlay, AlphaChannel: facts.AlphaChannel,
	}
	for _, blend := range facts.Blends {
		layer.Recolor.Blends = append(layer.Recolor.Blends, Blend{Channel: blend.Channel, Color: findColor(blend.Color)})
	}

	return layer
}

// resolveColors returns the color of each key of a coat's colors, as the records of its block or of
// an emblem's write it. An emblem is given the coat's, which it has where it writes none.
func (r *coatResolver) resolveColors(records []document.Record, coatColors []LayerColor) []LayerColor {
	colors := make([]LayerColor, len(r.facts.ColorKeys))
	copy(colors, coatColors)
	for position, key := range r.facts.ColorKeys {
		colors[position].Key, colors[position].List = key, nil
		written, ok := findLast(records, key)
		if !ok {
			continue
		}

		picked, list := r.pickValue(written)
		color := LayerColor{Name: picked.Value, Color: picked.Color}
		// A color may be another of the coat's, as in color1 = color2.
		if named := slices.Index(r.facts.ColorKeys, picked.Value); named >= 0 && coatColors != nil {
			color = coatColors[named]
		}

		color.Key, color.List = key, list
		colors[position] = color
	}

	return colors
}

func (r *coatResolver) resolveTexture(role LayerRole, record document.Record) Texture {
	picked, list := r.pickValue(record)
	texture := Texture{Key: record.Key, Name: picked.Value, List: list}
	if texture.Name == "" {
		return texture
	}

	found, ok := r.loadOrder.FindTexture(r.facts.Layers[role].TextureFolder + "/" + texture.Name)
	if !ok && strings.Contains(texture.Name, "/") {
		found, _ = r.loadOrder.FindTexture(texture.Name)
	}
	texture.Path = found

	return texture
}

// pickValue returns a record, or the option of the list it is drawn from that the coat is drawn
// with: the one picked, else the heaviest of those that need no trigger.
func (r *coatResolver) pickValue(record document.Record) (document.Record, *List) {
	if record.Tag != listTag {
		return record, nil
	}

	// The heaviest option may be a list too.
	drawn := findHeaviest(record.Records)
	for drawn.Tag == listTag {
		drawn = findHeaviest(drawn.Records)
	}

	list := &List{Key: record.Value, Site: record.Site}
	pick := slices.IndexFunc(r.picks, func(pick ListPick) bool { return pick.Site == record.Site })
	for _, option := range listOptions(record.Records) {
		if !slices.Contains(list.Options, option.Value) {
			list.Options = append(list.Options, option.Value)
		}
		if pick >= 0 && r.picks[pick].Option == option.Value {
			drawn = option
		}
	}
	list.Picked = drawn.Value

	return drawn, list
}

// listTag is the word before the key of a list that a value is drawn from.
const listTag = "list"

// findHeaviest returns the option of the most weight among a list's records, the first of several.
func findHeaviest(records []document.Record) document.Record {
	var found document.Record
	heaviest := -1.0
	for _, record := range records {
		if weight, ok := readWeight(record); ok && weight > heaviest {
			found, heaviest = record, weight
		}
	}

	return found
}

// listOptions returns the options among a list's records, with those of each list that is an option
// itself, and those that a block in it gives where its trigger holds.
func listOptions(records []document.Record) []document.Record {
	var options []document.Record
	for _, record := range records {
		if _, ok := readWeight(record); ok && record.Tag != listTag {
			options = append(options, record)

			continue
		}

		options = append(options, listOptions(record.Records)...)
	}

	return options
}

// readWeight returns the weight a list's option is written after, and false for what is no option.
func readWeight(record document.Record) (float64, bool) {
	weight, ok := jomini.ParseNumber(record.Key)

	return weight, ok && record.Value != ""
}

func (r *coatResolver) resolveMask(record document.Record, patternPath string) *Mask {
	mask := &Mask{TexturePath: patternPath}
	for _, number := range listNumbers(record) {
		mask.Numbers = append(mask.Numbers, int(number))
		if position := int(number) - 1; position >= 0 && position < len(r.facts.MaskChannels) {
			mask.Channels = append(mask.Channels, r.facts.MaskChannels[position])
		}
	}

	if len(mask.Numbers) == 0 {
		mask.Channels = r.facts.MaskChannels
	}

	return mask
}

// resolveInstances returns the instances that a layer's records write, and the one the game draws
// where they write none.
func resolveInstances(records []document.Record, defaults instanceFacts) []Instance {
	var instances []Instance
	for _, record := range records {
		if record.Key == instanceKey {
			instances = append(instances, resolveInstance(record, defaults))
		}
	}

	if instances == nil {
		instances = []Instance{{Position: defaults.Position, Scale: defaults.Scale, Depth: defaults.Depth}}
	}

	return instances
}

// instanceKey is the key of one drawing of a layer.
const instanceKey = "instance"

func resolveInstance(record document.Record, defaults instanceFacts) Instance {
	const (
		scaleKey    = "scale"
		rotationKey = "rotation"
		depthKey    = "depth"
	)

	instance := Instance{
		Site: &record.Site, Position: defaults.Position, Scale: defaults.Scale, Depth: defaults.Depth,
	}
	for _, property := range record.Records {
		numbers := listNumbers(property)
		if len(numbers) == 0 {
			continue
		}

		// One number stands for both of a pair.
		pair := [2]float64{numbers[0], numbers[min(1, len(numbers)-1)]}
		switch property.Key {
		case defaults.PositionKey:
			instance.Position = pair
		case scaleKey:
			instance.Scale = pair
		case rotationKey:
			instance.Rotation = numbers[0]
		case depthKey:
			instance.Depth = numbers[0]
		}
	}

	return instance
}

// fillDrawOrder gives each instance of a coat's layers its place in the order they are drawn: the
// deepest first, and of two as deep the one written first.
func fillDrawOrder(layers []Layer) {
	var instances []*Instance
	for _, layer := range layers {
		for position := range layer.Instances {
			instances = append(instances, &layer.Instances[position])
		}
	}

	slices.SortStableFunc(instances, func(first, second *Instance) int { return cmp.Compare(second.Depth, first.Depth) })
	for position, instance := range instances {
		instance.DrawOrder = position
	}
}

func (r *coatResolver) resolveShading() *Shading {
	if r.facts.Shading == nil {
		return nil
	}

	shading := *r.facts.Shading
	found, ok := r.loadOrder.FindTexture(shading.TexturePath)
	if !ok {
		return nil
	}
	shading.TexturePath = found

	return &shading
}

// findSize returns the size the game draws a coat at, in pixels, and 0 where its file says none.
func (r *coatResolver) findSize() (width, height int) {
	const sizeKey = "tile_size"

	loaded, _, ok := r.loadOrder.Mounts.FindLoaded(r.facts.AtlasesFile)
	if !ok {
		return 0, 0
	}

	for _, atlas := range r.loadOrder.FindDocument(loaded.Path).Records {
		if size, ok := findLast(atlas.Records, sizeKey); ok && len(size.Records) == 2 {
			// What is no number is 0, as a file with no size is.
			width, _ = strconv.Atoi(size.Records[0].Value)
			height, _ = strconv.Atoi(size.Records[1].Value)

			return width, height
		}
	}

	return 0, 0
}

// findLast returns the last record of a key, which is the one the game keeps.
func findLast(records []document.Record, key string) (document.Record, bool) {
	for _, record := range slices.Backward(records) {
		if record.Key == key {
			return record, true
		}
	}

	return document.Record{}, false
}

// listNumbers returns the number a record has or those its block holds, and none where one of them
// is no number.
func listNumbers(record document.Record) []float64 {
	written := record.Records
	if record.Value != "" {
		written = []document.Record{record}
	}

	var numbers []float64
	for _, value := range written {
		if value.Number == nil {
			return nil
		}

		numbers = append(numbers, *value.Number)
	}

	return numbers
}

// isInside reports whether a range is within another of the same file.
func isInside(inner, outer jomini.Range) bool {
	isAfter := inner.StartLine > outer.StartLine ||
		inner.StartLine == outer.StartLine && inner.StartColumn >= outer.StartColumn
	isBefore := inner.EndLine < outer.EndLine ||
		inner.EndLine == outer.EndLine && inner.EndColumn <= outer.EndColumn

	return isAfter && isBefore
}

// CoatChoices are what a coat's values are picked from.
type CoatChoices struct {
	// Textures are those of each role's folder, by name.
	Textures    map[LayerRole][]ImageChoice `json:"textures"`
	NamedColors []loadorder.NamedColor      `json:"namedColors"`

	// MaskNumbers are those a mask can hold.
	MaskNumbers []int `json:"maskNumbers"`

	// Frames are the masks that cut a coat as the game's coat designer shows it.
	Frames []ImageChoice `json:"frames"`
}

// An ImageChoice is an image file to pick, by the name script writes or the one the user reads.
type ImageChoice struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Origin string `json:"origin"`
}

// ListCoatChoices returns what a coat's values are picked from, the game's and the mods'.
func (s *Service) ListCoatChoices() (CoatChoices, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return CoatChoices{}, err
	}

	facts := &lookupFacts(open.Game).Coats
	choices := CoatChoices{
		Textures: map[LayerRole][]ImageChoice{}, NamedColors: open.LoadOrder.ListNamedColors(),
		Frames: listFrames(open.LoadOrder, facts.Frames),
	}
	for position := range facts.MaskChannels {
		choices.MaskNumbers = append(choices.MaskNumbers, position+1)
	}
	for role, layer := range facts.Layers {
		if layer.TextureFolder != "" {
			choices.Textures[role] = listTextures(open.LoadOrder, layer.TextureFolder)
		}
	}

	return choices, nil
}

// listTextures returns the images straight in a folder that the game reads, in the order of their
// names, the first of each.
func listTextures(loadOrder *loadorder.LoadOrder, folder string) []ImageChoice {
	var textures []ImageChoice
	for _, file := range loadOrder.Mounts.ListLoaded(folder+"/", files.FormatImage) {
		if below := file.PathBelowStage(); strings.EqualFold(path.Dir(below), folder) {
			textures = append(textures, ImageChoice{Label: path.Base(below), Path: file.Path, Origin: file.Origin})
		}
	}

	slices.SortStableFunc(textures, func(first, second ImageChoice) int { return cmp.Compare(first.Label, second.Label) })

	return slices.CompactFunc(textures, func(first, second ImageChoice) bool { return first.Label == second.Label })
}

// listFrames returns the frames whose masks the game has.
func listFrames(loadOrder *loadorder.LoadOrder, frames []frameFacts) []ImageChoice {
	const definesDatabase = "defines"

	var choices []ImageChoice
	for _, frame := range frames {
		maskPath := frame.Mask
		if frame.Define != "" {
			define, _ := loadOrder.FindRecord(definesDatabase, frame.Define, "")
			maskPath = fmt.Sprintf(frame.Mask, define.Value)
		}

		if found, ok := loadOrder.FindTexture(maskPath); ok {
			root, _ := loadOrder.Mounts.FindRoot(found)
			choices = append(choices, ImageChoice{Label: frame.Label, Path: found, Origin: root.Origin})
		}
	}

	return choices
}
