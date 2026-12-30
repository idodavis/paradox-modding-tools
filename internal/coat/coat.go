// Package coat resolves Paradox coat-of-arms script into drawing layers and computes AST edits
// that change coats of arms.
//
// Resolve follows coat aliases and parent coats, expands weighted template lists, inherits color
// slots, computes channel recolor blends and pattern masks, sorts layer instances by depth, and
// reads atlas tile size and cloth overlays from the game's facts. Edit functions take a parsed
// file tree and sites and return jomini edits, reporting an error when a site no longer matches a
// statement in the file or breaks a coat rule.
//
// # Robustness
//
// LookupRules returns false for an unknown game or one without coat rules. Resolve returns an
// empty Coat for a nil tree or out-of-range statement, stops alias and parent cycles, and omits
// missing textures or overlays rather than failing. Edit functions refuse edits on alias coats,
// unclosed blocks, duplicate patterns, or stale statement spans.
package coat

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
)

const (
	coatListTag  = "list"
	coatInstance = "instance"
	parentKey    = "parent"
	noParent     = "none"
)

// FileTree pairs a file identifier with its parsed jomini tree.
type FileTree struct {
	ID   int32
	Tree *jomini.Tree
}

// Site identifies a statement span inside one FileTree.
type Site struct {
	File int32       `json:"file"`
	Span jomini.Span `json:"span"`
}

// LayerRole is the script key that introduces one coat layer.
type LayerRole string

// LayerRole values handled specially during coat resolution; every other role in Rules.Layers is
// treated as an emblem layer.
const (
	RolePattern LayerRole = "pattern"
	RoleSub     LayerRole = "sub"
)

// Rules holds the game facts describing how a game lays out, colors, and previews coats of arms.
type Rules struct {
	AtlasesFile  string                    `yaml:"atlases_file"`
	ColorKeys    []string                  `yaml:"color_keys"`
	MaskChannels []string                  `yaml:"mask_channels"`
	NewFields    []string                  `yaml:"new_fields"`
	Layers       map[LayerRole]*LayerRules `yaml:"layers"`
	Shading      *Overlay                  `yaml:"shading"`
	Frames       []FrameRule               `yaml:"frames"`
	Source       facts.Source              `yaml:"-"`
}

// SetSource records the YAML source confidence of r.
func (r *Rules) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// LookupRules returns the coat-of-arms rules for a game, or false if the game has none.
func LookupRules(game string) (Rules, bool) {
	rows, err := facts.Rows[Rules](game, "coats")
	if err != nil || len(rows) == 0 {
		return Rules{}, false
	}

	return rows[0], true
}

// LayerRules holds the texture folder, recolor recipe, default instance, and new-layer templates
// for one LayerRole.
type LayerRules struct {
	TextureFolder string         `yaml:"texture_folder"`
	BaseColor     string         `yaml:"base_color"`
	Blends        []ChannelColor `yaml:"blends"`
	Overlay       *ChannelWeight `yaml:"overlay"`
	AlphaChannel  string         `yaml:"alpha_channel"`
	Instance      InstanceRules  `yaml:"instance"`
	NewTexture    string         `yaml:"new_texture"`
	NewFields     []string       `yaml:"new_fields"`
	NewInstance   string         `yaml:"new_instance"`
}

// ChannelColor maps one texture channel to the coat color key or resolved color laid on through it.
type ChannelColor struct {
	Channel  string       `json:"channel" yaml:"channel"`
	ColorKey string       `json:"-" yaml:"color"`
	Color    *jomini.RGBA `json:"color,omitempty" yaml:"-"`
}

// ChannelWeight pairs one texture channel with its blend weight.
type ChannelWeight struct {
	Channel string  `json:"channel" yaml:"channel"`
	Weight  float64 `json:"strength" yaml:"strength"`
}

// InstanceRules holds the default placement of a layer when no instance block is written.
type InstanceRules struct {
	PositionKey string     `yaml:"position_key"`
	Position    [2]float64 `yaml:"position"`
	Scale       [2]float64 `yaml:"scale"`
	Depth       float64    `yaml:"depth"`
}

// FrameRule describes one coat preview frame mask. When Define is set, its value fills %s in Mask.
type FrameRule struct {
	Label  string `yaml:"label"`
	Define string `yaml:"define"`
	Mask   string `yaml:"mask"`
}

// Overlay describes the cloth overlay and grain texture laid over a coat.
type Overlay struct {
	TexturePath string        `json:"texturePath" yaml:"texture"`
	Overlay     ChannelWeight `json:"overlay" yaml:"overlay"`
	Grain       ChannelWeight `json:"grain" yaml:"grain"`
}

// Coat is a coat of arms resolved into layers ready to draw.
type Coat struct {
	Key    string `json:"key"`
	Site   Site   `json:"site"`
	Script string `json:"script"`
	Width  int    `json:"width"`
	Height int    `json:"height"`

	// Layers stand with the pattern first, emblems next, and subs last. Instance.DrawOrder gives
	// the paint order across all layers.
	Layers []Layer `json:"layers"`

	// Shading is nil when the game shades no coat or for the coat of a sub layer.
	Shading *Overlay `json:"shading"`
}

// Layer is one resolved layer of a coat of arms.
type Layer struct {
	Role      LayerRole `json:"role"`
	Site      Site      `json:"site"`
	BlockSite Site      `json:"blockSite"`
	IsOwn     bool      `json:"isOwn"`
	Writer    string    `json:"writer,omitempty"`

	Texture     LayerTexture `json:"texture"`
	Colors      []LayerColor `json:"colors"`
	Recolor     *Recolor     `json:"recolor"`
	Mask        *Mask        `json:"mask"`
	PositionKey string       `json:"positionKey"`
	Instances   []Instance   `json:"instances"`
	Coat        *Coat        `json:"coat"`
}

// LayerTexture describes the resolved texture for one coat layer.
type LayerTexture struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Path string `json:"path"`
	List *List  `json:"list"`
}

// LayerColor describes one resolved color slot of a coat layer.
type LayerColor struct {
	Key   string       `json:"key"`
	Name  string       `json:"name"`
	Color *jomini.RGBA `json:"color"`
	List  *List        `json:"list"`
}

// List describes a weighted template list referenced through a list tag.
type List struct {
	Key     string   `json:"key"`
	Site    Site     `json:"site"`
	Options []string `json:"options"`
	Picked  string   `json:"picked"`
}

// ListPick overrides the default heaviest option picked for a List at Site.
type ListPick struct {
	Site   Site   `json:"site"`
	Option string `json:"option"`
}

// Recolor describes how a layer's texture channels map to coat colors.
type Recolor struct {
	Base         *jomini.RGBA   `json:"base"`
	Blends       []ChannelColor `json:"blends"`
	Overlay      *ChannelWeight `json:"overlay"`
	AlphaChannel string         `json:"alphaChannel"`
}

// Mask specifies which pattern channels reveal an emblem layer.
type Mask struct {
	TexturePath string      `json:"texturePath"`
	Span        jomini.Span `json:"span"`
	Numbers     []int       `json:"numbers"`
	Channels    []string    `json:"channels"`
}

// Instance is one placed copy of a layer on the coat canvas.
type Instance struct {
	Site      *Site      `json:"site"`
	Position  [2]float64 `json:"position"`
	Scale     [2]float64 `json:"scale"`
	Rotation  float64    `json:"rotation"`
	Depth     float64    `json:"depth"`
	DrawOrder int        `json:"drawOrder"`
}

// Finder supplies cross-file lookups from the load order needed to resolve a coat of arms.
type Finder interface {
	Coat(key string) (FileTree, int32)
	Color(key string) (jomini.RGBA, bool)
	Texture(relativePath string) (string, bool)
	List(key string) (FileTree, int32)
	File(relativePath string) FileTree
}

// Resolve resolves one coat-of-arms statement using the game's rules, optional list picks, and
// cross-file lookups. A nil finder resolves only what the statement itself holds.
func Resolve(
	file FileTree,
	statement int32,
	rules Rules,
	picks []ListPick,
	finder Finder,
) Coat {
	if file.Tree == nil || statement <= 0 || int(statement) >= len(file.Tree.Statements) {
		return Coat{}
	}

	var pickMap map[Site]string
	if len(picks) > 0 {
		pickMap = make(map[Site]string, len(picks))
		for _, pick := range picks {
			pickMap[pick.Site] = pick.Option
		}
	}

	stmt := file.Tree.Statements[statement]
	rootSite := Site{File: file.ID, Span: stmt.Span}
	r := &resolver{
		rules:    rules,
		picks:    pickMap,
		finder:   finder,
		rootSite: rootSite,
	}

	targetFile, targetStmt := r.followAlias(file, statement, make(map[string]bool))
	width, height := r.resolveSize()

	return Coat{
		Key:     file.Tree.Unquoted(stmt.Key),
		Site:    rootSite,
		Script:  stmtInside(file.Tree, statement),
		Width:   width,
		Height:  height,
		Layers:  r.resolveLayers(targetFile, targetStmt, FileTree{}, nil, nil),
		Shading: r.resolveShading(),
	}
}

type resolver struct {
	rules    Rules
	picks    map[Site]string
	finder   Finder
	rootSite Site
}

type stmtEntry struct {
	file   FileTree
	stmt   int32
	writer string
}

func (r *resolver) followAlias(
	file FileTree,
	stmt int32,
	seen map[string]bool,
) (FileTree, int32) {
	for file.Tree != nil && stmt > 0 && int(stmt) < len(file.Tree.Statements) {
		cur := file.Tree.Statements[stmt]
		if cur.IsBlock() || cur.Value.IsEmpty() || r.finder == nil {
			break
		}

		targetKey := file.Tree.Unquoted(cur.Value)
		if targetKey == "" || seen[targetKey] {
			break
		}

		seen[targetKey] = true
		nextFile, nextStmt := r.finder.Coat(targetKey)
		if nextFile.Tree == nil || nextStmt <= 0 {
			break
		}

		file, stmt = nextFile, nextStmt
	}

	return file, stmt
}

func (r *resolver) listCoatEntries(file FileTree, stmt int32, seen map[string]bool) []stmtEntry {
	var own []stmtEntry
	for child := range file.Tree.Children(stmt) {
		own = append(own, stmtEntry{file: file, stmt: child})
	}

	parentEntry, ok := findLastEntry(own, parentKey)
	if !ok || r.finder == nil {
		return own
	}

	parentCoat := parentEntry.file.Tree.Unquoted(parentEntry.file.Tree.Statements[parentEntry.stmt].Value)
	if parentCoat == "" || strings.EqualFold(parentCoat, noParent) || seen[parentCoat] {
		return own
	}

	seen[parentCoat] = true
	parentFile, parentStmt := r.finder.Coat(parentCoat)
	if parentFile.Tree == nil || parentStmt <= 0 {
		return own
	}

	parentFile, parentStmt = r.followAlias(parentFile, parentStmt, seen)
	if !parentFile.Tree.Statements[parentStmt].IsBlock() {
		return own
	}

	hasEmblems := slices.ContainsFunc(own, r.isEmblemEntry)
	var inherited []stmtEntry
	for _, entry := range r.listCoatEntries(parentFile, parentStmt, seen) {
		key := entryKey(entry)
		if key == coatInstance || (hasEmblems && r.isEmblemEntry(entry)) {
			continue
		}

		entry.writer = cmp.Or(entry.writer, parentCoat)
		inherited = append(inherited, entry)
	}

	return append(inherited, own...)
}

func (r *resolver) isEmblemEntry(entry stmtEntry) bool {
	role := LayerRole(entryKey(entry))

	return r.rules.Layers[role] != nil && role != RolePattern && role != RoleSub
}

func (r *resolver) resolveLayers(
	file FileTree,
	stmt int32,
	subFile FileTree,
	subEntries []stmtEntry,
	subInherited []LayerColor,
) []Layer {
	if file.Tree == nil || stmt <= 0 || !file.Tree.Statements[stmt].IsBlock() {
		return nil
	}

	seen := map[string]bool{file.Tree.Unquoted(file.Tree.Statements[stmt].Key): true}
	entries := r.listCoatEntries(file, stmt, seen)

	colors := r.resolveColors(entries, nil)
	if subFile.Tree != nil && len(subEntries) > 0 {
		colors = r.resolveColors(subEntries, colors)
		for i := range colors {
			if colors[i].Color == nil && i < len(subInherited) {
				colors[i] = subInherited[i]
			}
		}
	}

	coatSite := Site{File: file.ID, Span: file.Tree.Statements[stmt].Span}
	var layers []Layer
	patternPath := ""
	if pattern, ok := findLastEntry(entries, string(RolePattern)); ok {
		layer := r.makeLayer(pattern, coatSite, colors)
		layer.Texture = r.resolveTexture(RolePattern, pattern)
		patternPath = layer.Texture.Path
		layers = append(layers, layer)
	}

	var subs []Layer
	for _, entry := range entries {
		role := LayerRole(entryKey(entry))
		switch {
		case r.rules.Layers[role] == nil || role == RolePattern:
		case role == RoleSub && subFile.Tree == nil:
			subs = append(subs, r.resolveSub(entry, colors))
		case role != RoleSub:
			layers = append(layers, r.resolveEmblem(entry, colors, patternPath))
		}
	}

	layers = append(layers, subs...)
	fillDrawOrder(layers)

	return layers
}

func (r *resolver) resolveEmblem(
	entry stmtEntry,
	coatColors []LayerColor,
	patternPath string,
) Layer {
	const (
		textureKey = "texture"
		maskKey    = "mask"
	)

	children := childEntries(entry)
	site := entrySite(entry)
	colors := r.resolveColors(children, coatColors)
	layer := r.makeLayer(entry, site, colors)
	layer.Texture.Key = textureKey
	if textureStmt, ok := findLastEntry(children, textureKey); ok {
		layer.Texture = r.resolveTexture(layer.Role, textureStmt)
	}

	if maskStmt, ok := findLastEntry(children, maskKey); ok {
		layer.Mask = r.resolveMask(maskStmt, patternPath)
	}

	return layer
}

func (r *resolver) resolveSub(entry stmtEntry, coatColors []LayerColor) Layer {
	children := childEntries(entry)
	site := entrySite(entry)
	layer := r.makeLayer(entry, site, nil)
	parentCoat := ""
	if parentStmt, ok := findLastEntry(children, parentKey); ok {
		parentCoat = entryValue(parentStmt)
	}

	var childLayers []Layer
	if parentCoat != "" && !strings.EqualFold(parentCoat, noParent) && r.finder != nil {
		if parentFile, parentStmt := r.finder.Coat(parentCoat); parentFile.Tree != nil && parentStmt > 0 {
			parentFile, parentStmt = r.followAlias(parentFile, parentStmt, map[string]bool{parentCoat: true})
			childLayers = r.resolveLayers(parentFile, parentStmt, entry.file, children, coatColors)
		}
	}

	layer.Coat = &Coat{
		Key:    parentCoat,
		Site:   site,
		Layers: childLayers,
	}

	return layer
}

func (r *resolver) makeLayer(
	entry stmtEntry,
	blockSite Site,
	colors []LayerColor,
) Layer {
	site := entrySite(entry)
	role := LayerRole(entryKey(entry))
	isOwn := site.File == r.rootSite.File &&
		r.rootSite.Span.Start <= site.Span.Start &&
		site.Span.End <= r.rootSite.Span.End
	layer := Layer{
		Role:      role,
		Site:      site,
		BlockSite: blockSite,
		IsOwn:     isOwn,
		Writer:    entry.writer,
		Colors:    colors,
	}

	layerRules := r.rules.Layers[role]
	if layerRules == nil {
		return layer
	}

	layer.PositionKey = layerRules.Instance.PositionKey
	if layer.PositionKey != "" {
		layer.Instances = r.resolveInstances(childEntries(entry), layerRules.Instance)
	}

	if len(layerRules.Blends) == 0 {
		return layer
	}

	slotColor := func(key string) *jomini.RGBA {
		position := slices.Index(r.rules.ColorKeys, key)
		if position < 0 || position >= len(colors) {
			return nil
		}

		return colors[position].Color
	}

	recolor := &Recolor{
		Base:         slotColor(layerRules.BaseColor),
		Overlay:      layerRules.Overlay,
		AlphaChannel: layerRules.AlphaChannel,
	}
	for _, blend := range layerRules.Blends {
		recolor.Blends = append(recolor.Blends, ChannelColor{
			Channel:  blend.Channel,
			ColorKey: blend.ColorKey,
			Color:    slotColor(blend.ColorKey),
		})
	}

	layer.Recolor = recolor

	return layer
}

func (r *resolver) resolveColors(
	entries []stmtEntry,
	coatColors []LayerColor,
) []LayerColor {
	colors := make([]LayerColor, len(r.rules.ColorKeys))
	copy(colors, coatColors)
	for i, key := range r.rules.ColorKeys {
		colors[i].Key = key
		colors[i].List = nil
		stmt, ok := findLastEntry(entries, key)
		if !ok {
			continue
		}

		pickedEntry, list := r.pickValue(stmt)
		color := r.resolveColor(pickedEntry, coatColors)
		color.Key = key
		color.List = list
		colors[i] = color
	}

	return colors
}

func (r *resolver) resolveColor(
	entry stmtEntry,
	coatColors []LayerColor,
) LayerColor {
	if entry.file.Tree == nil || entry.stmt <= 0 {
		return LayerColor{}
	}

	if entry.file.Tree.Statements[entry.stmt].IsBlock() {
		if parsedColor, ok := jomini.ToColor(entry.file.Tree, entry.stmt); ok {
			return LayerColor{Color: &parsedColor}
		}

		return LayerColor{}
	}

	label := entryValue(entry)
	if label == "" {
		return LayerColor{}
	}

	if slot := slices.Index(r.rules.ColorKeys, label); slot >= 0 && slot < len(coatColors) {
		return coatColors[slot]
	}

	color := LayerColor{Name: label}
	if r.finder != nil {
		if resolvedColor, ok := r.finder.Color(label); ok {
			color.Color = &resolvedColor
		}
	}

	return color
}

func (r *resolver) resolveTexture(role LayerRole, entry stmtEntry) LayerTexture {
	pickedEntry, list := r.pickValue(entry)
	label := ""
	if pickedEntry.file.Tree != nil && pickedEntry.stmt > 0 {
		label = entryValue(pickedEntry)
	}

	texture := LayerTexture{
		Key:  entryKey(entry),
		Name: label,
		List: list,
	}
	if label == "" || r.finder == nil {
		return texture
	}

	if layerRules := r.rules.Layers[role]; layerRules != nil && layerRules.TextureFolder != "" {
		if texturePath, ok := r.finder.Texture(layerRules.TextureFolder + "/" + label); ok {
			texture.Path = texturePath

			return texture
		}
	}

	if strings.Contains(label, "/") {
		if texturePath, ok := r.finder.Texture(label); ok {
			texture.Path = texturePath
		}
	}

	return texture
}

func (r *resolver) pickValue(entry stmtEntry) (stmtEntry, *List) {
	cur := entry.file.Tree.Statements[entry.stmt]
	if entry.file.Tree.Unquoted(cur.Tag) != coatListTag {
		return entry, nil
	}

	site := entrySite(entry)
	listKey := entryValue(entry)
	list := &List{Key: listKey, Site: site}
	if listKey == "" || r.finder == nil {
		return stmtEntry{}, list
	}

	listFile, listStmt := r.finder.List(listKey)
	if listFile.Tree == nil || listStmt <= 0 {
		return stmtEntry{}, list
	}

	children := childEntries(stmtEntry{file: listFile, stmt: listStmt})
	best := r.heaviestOption(children, map[string]bool{listKey: true})
	var options []stmtEntry
	r.listOptions(children, map[string]bool{listKey: true}, &options)

	override, hasPick := r.picks[site]
	for _, option := range options {
		value := entryValue(option)
		if !slices.Contains(list.Options, value) {
			list.Options = append(list.Options, value)
		}

		if hasPick && override == value {
			best = option
		}
	}

	if best.file.Tree != nil && best.stmt > 0 {
		list.Picked = entryValue(best)
	}

	return best, list
}

func (r *resolver) heaviestOption(entries []stmtEntry, seen map[string]bool) stmtEntry {
	var best stmtEntry
	heaviest := -1.0

	for _, entry := range entries {
		weight, ok := listWeight(entry)
		if !ok || weight <= heaviest {
			continue
		}

		heaviest = weight
		best = entry
	}

	if best.file.Tree == nil || best.stmt <= 0 || r.finder == nil {
		return best
	}

	cur := best.file.Tree.Statements[best.stmt]
	if best.file.Tree.Unquoted(cur.Tag) != coatListTag {
		return best
	}

	nextKey := entryValue(best)
	if nextKey == "" || seen[nextKey] {
		return best
	}

	seen[nextKey] = true
	nextFile, nextStmt := r.finder.List(nextKey)
	if nextFile.Tree == nil || nextStmt <= 0 {
		return best
	}

	return r.heaviestOption(childEntries(stmtEntry{file: nextFile, stmt: nextStmt}), seen)
}

func (r *resolver) listOptions(entries []stmtEntry, seen map[string]bool, options *[]stmtEntry) {
	for _, entry := range entries {
		_, isWeighted := listWeight(entry)
		cur := entry.file.Tree.Statements[entry.stmt]
		if isWeighted && entry.file.Tree.Unquoted(cur.Tag) == coatListTag {
			nextKey := entryValue(entry)
			if nextKey != "" && !seen[nextKey] && r.finder != nil {
				seen[nextKey] = true
				if nextFile, nextStmt := r.finder.List(nextKey); nextFile.Tree != nil && nextStmt > 0 {
					r.listOptions(childEntries(stmtEntry{file: nextFile, stmt: nextStmt}), seen, options)
				}
			}

			continue
		}

		if isWeighted {
			*options = append(*options, entry)

			continue
		}

		if cur.IsBlock() {
			r.listOptions(childEntries(entry), seen, options)
		}
	}
}

func (r *resolver) resolveMask(entry stmtEntry, patternPath string) *Mask {
	mask := &Mask{
		TexturePath: patternPath,
		Span:        entry.file.Tree.Statements[entry.stmt].Span,
	}
	for _, number := range coatNumbers(entry) {
		slot := int(number)
		mask.Numbers = append(mask.Numbers, slot)
		if position := slot - 1; position >= 0 && position < len(r.rules.MaskChannels) {
			mask.Channels = append(mask.Channels, r.rules.MaskChannels[position])
		}
	}

	if len(mask.Numbers) == 0 {
		mask.Channels = slices.Clone(r.rules.MaskChannels)
	}

	return mask
}

func (r *resolver) resolveSize() (int, int) {
	const tileSizeKey = "tile_size"

	if r.finder == nil || r.rules.AtlasesFile == "" {
		return 0, 0
	}

	atlasFile := r.finder.File(r.rules.AtlasesFile)
	if atlasFile.Tree == nil {
		return 0, 0
	}

	for top := range atlasFile.Tree.Children(0) {
		tileSize, ok := findLastEntry(childEntries(stmtEntry{file: atlasFile, stmt: top}), tileSizeKey)
		if !ok {
			continue
		}

		parts := childEntries(tileSize)
		if len(parts) != 2 {
			continue
		}

		width, _ := strconv.Atoi(entryValue(parts[0]))
		height, _ := strconv.Atoi(entryValue(parts[1]))

		return width, height
	}

	return 0, 0
}

func (r *resolver) resolveShading() *Overlay {
	if r.rules.Shading == nil || r.finder == nil {
		return nil
	}

	texturePath, ok := r.finder.Texture(r.rules.Shading.TexturePath)
	if !ok {
		return nil
	}

	shading := *r.rules.Shading
	shading.TexturePath = texturePath

	return &shading
}

func (r *resolver) resolveInstances(entries []stmtEntry, defaults InstanceRules) []Instance {
	var instances []Instance
	for _, child := range entries {
		if entryKey(child) == coatInstance {
			instances = append(instances, r.resolveInstance(child, defaults))
		}
	}

	if len(instances) == 0 {
		instances = []Instance{{
			Position: defaults.Position,
			Scale:    defaults.Scale,
			Depth:    defaults.Depth,
		}}
	}

	return instances
}

func (r *resolver) resolveInstance(entry stmtEntry, defaults InstanceRules) Instance {
	site := entrySite(entry)
	instance := Instance{
		Site:     &site,
		Position: defaults.Position,
		Scale:    defaults.Scale,
		Depth:    defaults.Depth,
	}

	for _, field := range childEntries(entry) {
		numbers := coatNumbers(field)
		if len(numbers) == 0 {
			continue
		}

		pair := [2]float64{numbers[0], numbers[min(1, len(numbers)-1)]}
		switch entryKey(field) {
		case defaults.PositionKey:
			instance.Position = pair
		case "scale":
			instance.Scale = pair
		case "rotation":
			instance.Rotation = numbers[0]
		case "depth":
			instance.Depth = numbers[0]
		}
	}

	return instance
}

func fillDrawOrder(layers []Layer) {
	var instances []*Instance
	for i := range layers {
		for j := range layers[i].Instances {
			instances = append(instances, &layers[i].Instances[j])
		}
	}

	slices.SortStableFunc(instances, func(first, second *Instance) int {
		return cmp.Compare(second.Depth, first.Depth)
	})
	for i, instance := range instances {
		instance.DrawOrder = i
	}
}

func childEntries(parent stmtEntry) []stmtEntry {
	var out []stmtEntry
	for child := range parent.file.Tree.Children(parent.stmt) {
		out = append(out, stmtEntry{file: parent.file, stmt: child, writer: parent.writer})
	}

	return out
}

func entrySite(entry stmtEntry) Site {
	return Site{File: entry.file.ID, Span: entry.file.Tree.Statements[entry.stmt].Span}
}

func entryKey(entry stmtEntry) string {
	return entry.file.Tree.Unquoted(entry.file.Tree.Statements[entry.stmt].Key)
}

func entryValue(entry stmtEntry) string {
	return entry.file.Tree.Unquoted(entry.file.Tree.Statements[entry.stmt].Value)
}

func findLastEntry(entries []stmtEntry, key string) (stmtEntry, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entryKey(entries[i]) == key {
			return entries[i], true
		}
	}

	return stmtEntry{}, false
}

func listWeight(entry stmtEntry) (float64, bool) {
	cur := entry.file.Tree.Statements[entry.stmt]
	if cur.Key.IsEmpty() || cur.Value.IsEmpty() || cur.IsBlock() {
		return 0, false
	}

	return entry.file.Tree.ResolveNumber(cur.Key)
}

func coatNumbers(entry stmtEntry) []float64 {
	cur := entry.file.Tree.Statements[entry.stmt]
	if !cur.IsBlock() {
		number, ok := entry.file.Tree.ResolveNumber(cur.Value)
		if !ok {
			return nil
		}

		return []float64{number}
	}

	var numbers []float64
	for child := range entry.file.Tree.Children(entry.stmt) {
		childStmt := entry.file.Tree.Statements[child]
		if !childStmt.IsListed() {
			return nil
		}

		number, ok := entry.file.Tree.ResolveNumber(childStmt.Value)
		if !ok {
			return nil
		}

		numbers = append(numbers, number)
	}

	return numbers
}

func stmtInside(tree *jomini.Tree, stmt int32) string {
	block := tree.Statements[stmt].Block
	if block.End <= block.Start+1 || block.End > len(tree.Src) {
		return ""
	}

	return strings.TrimSpace(tree.Src[block.Start+1 : block.End-1])
}
