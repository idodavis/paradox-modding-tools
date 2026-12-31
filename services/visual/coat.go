package visual

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

const (
	fallbackCSSColor = "rgba(0, 0, 0, 0)"
	missingListMark  = "missing:"
	coatListTag      = "list"
	coatInstanceKey  = "instance"
	coatParentKey    = "parent"
	coatNoParent     = "none"
	layerRolePattern = "pattern"
	layerRoleSub     = "sub"
)

// An Instance is one resolved placement of a coat layer on the field.
type Instance struct {
	Position [2]float64   `json:"position"`
	Scale    [2]float64   `json:"scale"`
	Rotation float64      `json:"rotation"`
	Depth    float64      `json:"depth"`
	Rank     int          `json:"rank"`
	Range    jomini.Range `json:"range"`

	site *coatSite
}

// A ChannelWeight pairs a texture channel ("r", "g", "b" or "a") with its weight.
type ChannelWeight struct {
	Channel  string  `json:"channel"`
	Strength float64 `json:"strength"`
}

// A ChannelColor maps one texture channel to a CSS color.
type ChannelColor struct {
	Channel string `json:"channel"`
	Color   string `json:"color"`
}

// A Recolor describes how a layer's texture channels map to CSS colors.
type Recolor struct {
	Start   string         `json:"start"`
	Blends  []ChannelColor `json:"blends"`
	Overlay ChannelWeight  `json:"overlay"`
	Alpha   string         `json:"alpha"`
}

// A CoatOverlay describes the cloth overlay and grain texture laid over a coat.
type CoatOverlay struct {
	Path    string        `json:"path"`
	Overlay ChannelWeight `json:"overlay"`
	Grain   ChannelWeight `json:"grain"`
}

// A CoatList is a weighted template list from which a layer's texture or color was picked.
type CoatList struct {
	ID      string   `json:"id"`
	Key     string   `json:"key"`
	Options []string `json:"options"`
	Picked  string   `json:"picked"`

	site coatSite
}

// A Layer is one resolved layer of a coat of arms: a pattern, an emblem or a sub-coat.
type Layer struct {
	Role         string            `json:"role"`
	Texture      string            `json:"texture"`
	Path         string            `json:"path"`
	IsEmblem     bool              `json:"isEmblem"`
	Writer       string            `json:"writer"`
	Mask         string            `json:"mask"`
	MaskRange    jomini.Range      `json:"maskRange"`
	Regions      []int             `json:"regions"`
	MaskChannels []string          `json:"maskChannels"`
	Colors       []string          `json:"colors"`
	ColorNames   []string          `json:"colorNames"`
	Recolor      *Recolor          `json:"recolor"`
	Lists        []CoatList        `json:"lists"`
	Inputs       map[string]string `json:"inputs"`
	Instances    []Instance        `json:"instances"`
	Sub          *Coat             `json:"sub,omitempty"`
	Range        jomini.Range      `json:"range"`
	Place        workspace.Place   `json:"place"`

	site  coatSite
	isOwn bool
}

// A Coat is a coat of arms resolved into drawing layers with their workspace places and ranges.
type Coat struct {
	Key       string          `json:"key"`
	Layers    []Layer         `json:"layers"`
	Range     jomini.Range    `json:"range"`
	Place     workspace.Place `json:"place"`
	Body      jomini.Range    `json:"body"`
	Width     int             `json:"width"`
	Height    int             `json:"height"`
	Shading   *CoatOverlay    `json:"shading"`
	Regions   []int           `json:"regions"`
	ColorKeys []string        `json:"colorKeys"`

	site   coatSite
	script string
}

type coatFileTree struct {
	ID   int32
	Tree *jomini.Tree
}

type coatSite struct {
	File int32
	Span jomini.Span
}

type coatListPick struct {
	Site   coatSite
	Option string
}

type coatFinder interface {
	Coat(key string) (coatFileTree, int32)
	Color(key string) (jomini.RGBA, bool)
	Texture(relativePath string) (string, bool)
	List(key string) (coatFileTree, int32)
	File(relativePath string) coatFileTree
	LocateSite(site coatSite) (workspace.Place, *jomini.Tree, jomini.Range)
	FormatListID(site coatSite) string
}

type blendRule struct {
	Channel  string
	ColorKey string
}

type instanceRules struct {
	PositionKey string
	Position    [2]float64
	Scale       [2]float64
	Depth       float64
}

type layerRules struct {
	BaseColor    string
	Blends       []blendRule
	Overlay      *ChannelWeight
	AlphaChannel string
	Instance     instanceRules
	NewTexture   string
	NewFields    []string
	NewInstance  string
}

type frameRule struct {
	Label  string
	Define string
	Mask   string
}

type coatRules struct {
	AtlasesFile  string
	ColorKeys    []string
	MaskChannels []string
	NewFields    []string
	Layers       map[string]*layerRules
	Shading      *CoatOverlay
	Frames       []frameRule
}

const (
	colorSlot1 = "color1"
	colorSlot2 = "color2"
	colorSlot3 = "color3"
)

var sharedCoatRules = coatRules{
	AtlasesFile:  "common/coat_of_arms/options/atlases.txt",
	MaskChannels: []string{"r", "g", "b"},
	NewFields:    []string{`color1 = "white"`, `color2 = "black"`},
	Layers: map[string]*layerRules{
		layerRolePattern: {
			Blends: []blendRule{
				{Channel: "r", ColorKey: colorSlot1},
				{Channel: "g", ColorKey: colorSlot2},
				{Channel: "b", ColorKey: colorSlot3},
			},
			NewTexture: "pattern_solid",
			NewFields:  []string{`pattern = "%s"`},
		},
		"colored_emblem": {
			BaseColor: colorSlot1,
			Blends: []blendRule{
				{Channel: "g", ColorKey: colorSlot2},
				{Channel: "r", ColorKey: colorSlot3},
			},
			Overlay:      &ChannelWeight{Channel: "b", Strength: 1},
			AlphaChannel: "a",
			Instance:     instanceRules{PositionKey: "position", Position: [2]float64{0.5, 0.5}, Scale: [2]float64{1, 1}, Depth: 0.01},
			NewFields:    []string{`texture = "%s"`, `color1 = "white"`},
			NewInstance:  "instance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }",
		},
		"textured_emblem": {
			Instance:    instanceRules{PositionKey: "position", Position: [2]float64{0.5, 0.5}, Scale: [2]float64{1, 1}, Depth: 0.01},
			NewFields:   []string{`texture = "%s"`},
			NewInstance: "instance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }",
		},
		layerRoleSub: {
			Instance:    instanceRules{PositionKey: "offset", Position: [2]float64{0, 0}, Scale: [2]float64{1, 1}},
			NewFields:   []string{`parent = "%s"`},
			NewInstance: "instance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } }",
		},
	},
}

type coatGame string

type coatExtra struct {
	shading *CoatOverlay
	frames  []frameRule
}

// gameCoatExtras holds the shading and the frame masks of a game that has them, read from its
// NCoatOfArms defines and the textures of gfx/coat_of_arms and gfx/interface.
var gameCoatExtras = map[coatGame]coatExtra{
	game.CK3: {
		shading: &CoatOverlay{
			Path:    "gfx/coat_of_arms/coa_mask_texture.dds",
			Overlay: ChannelWeight{Channel: "b", Strength: 0.2},
			Grain:   ChannelWeight{Channel: "g", Strength: 2},
		},
		frames: []frameRule{
			{Label: "Dynasty", Define: "NCoatOfArms|DEFAULT_DYNASTY_COA_FRAME_NAME", Mask: "gfx/interface/coat_of_arms/frames/%s_mask.dds"},
			{Label: "House", Define: "NCoatOfArms|DEFAULT_HOUSE_COA_FRAME_NAME", Mask: "gfx/interface/coat_of_arms/frames/%s_mask.dds"},
			{Label: "Title", Mask: "gfx/interface/coat_of_arms/title_mask.dds"},
			{Label: "Realm", Mask: "gfx/interface/icons/realm_frames/_default_mask.dds"},
		},
	},
}

func lookupCoatRules(gameID string) (coatRules, error) {
	loaded, err := facts.LoadGame(gameID)
	if err != nil {
		return coatRules{}, err
	}

	extra := gameCoatExtras[coatGame(gameID)]
	rules := sharedCoatRules
	rules.ColorKeys, _ = loaded.Types.Enums.Lookup("coat_color")
	rules.Shading, rules.Frames = extra.shading, extra.frames

	return rules, nil
}

// ResolveCoat resolves the coat named key in filePath using optional list picks keyed by list ID.
func (s *Service) ResolveCoat(filePath, key string, picks map[string]string) (Coat, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return Coat{}, err
	}

	return resolveCoat(finder.openFile, defStmt, rules, finder.parseListPicks(picks), finder), nil
}

func (s *Service) openCoat(
	filePath, key string,
) (*workspace.Workspace, *workspaceFinder, coatRules, int32, error) {
	ws, rules, err := s.openCoatRules(filePath)
	if err != nil {
		return nil, nil, coatRules{}, 0, err
	}

	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, nil, coatRules{}, 0, err
	}

	finder := newWorkspaceFinder(ws, filePath, document)
	defStmt := finder.findInOpenFile(lang.CoatDatabase, key)
	if defStmt <= 0 {
		return nil, nil, coatRules{}, 0, fmt.Errorf("%s does not define coat %s", filePath, key)
	}

	return ws, finder, rules, defStmt, nil
}

func definesOwn(record *lang.Record, database string) bool {
	def := record.Definition

	return record.Defines && !def.Local && def.IsOwn() && def.Database == database
}

type layerColor struct {
	Name  string
	Color *jomini.RGBA
	List  *CoatList
}

type coatResolver struct {
	rules    coatRules
	picks    map[coatSite]string
	finder   coatFinder
	rootSite coatSite
}

type stmtEntry struct {
	file   coatFileTree
	stmt   int32
	writer string
}

func resolveCoat(
	file coatFileTree,
	statement int32,
	rules coatRules,
	picks []coatListPick,
	finder coatFinder,
) Coat {
	if file.Tree == nil || statement <= 0 || int(statement) >= len(file.Tree.Statements) {
		return Coat{}
	}

	var pickMap map[coatSite]string
	if len(picks) > 0 {
		pickMap = make(map[coatSite]string, len(picks))
		for _, pick := range picks {
			pickMap[pick.Site] = pick.Option
		}
	}

	stmt := file.Tree.Statements[statement]
	rootSite := coatSite{File: file.ID, Span: stmt.Span}
	r := &coatResolver{rules: rules, picks: pickMap, finder: finder, rootSite: rootSite}
	targetFile, targetStmt := r.followAlias(file, statement, make(map[string]bool))
	targetKey := targetFile.Tree.Unquoted(targetFile.Tree.Statements[targetStmt].Key)
	entries := r.listCoatEntries(targetFile, targetStmt, map[string]bool{targetKey: true})
	width, height := r.resolveSize()
	layers := r.resolveLayers(entries, r.resolveColors(entries, nil))

	return r.buildCoat(file.Tree.Unquoted(stmt.Key), rootSite, stmtInside(file.Tree, statement),
		width, height, layers, r.resolveShading(), true)
}

func (r *coatResolver) buildCoat(
	key string, site coatSite, script string, width, height int,
	layers []Layer, shading *CoatOverlay, topLevel bool,
) Coat {
	var place workspace.Place
	var tree *jomini.Tree
	var rng jomini.Range
	if r.finder != nil {
		place, tree, rng = r.finder.LocateSite(site)
	}

	regions := make([]int, len(r.rules.MaskChannels))
	for i := range regions {
		regions[i] = i + 1
	}

	if layers == nil {
		layers = []Layer{}
	}

	out := Coat{
		Key:       key,
		Layers:    layers,
		Range:     rng,
		Place:     place,
		Width:     width,
		Height:    height,
		Shading:   shading,
		Regions:   regions,
		ColorKeys: slices.Clone(r.rules.ColorKeys),
		site:      site,
		script:    script,
	}

	if topLevel && tree != nil {
		if stmt := tree.FindStatement(site.Span.Start); stmt > 0 {
			for cur := stmt; cur > 0; cur = tree.Statements[cur].Parent {
				if tree.Statements[cur].Span == site.Span && tree.Statements[cur].IsBlock() {
					block := tree.Statements[cur].Block
					bodySpan := jomini.Span{Start: block.Start + 1, End: block.End - 1}
					out.Body = jomini.ToRange(tree.Src, tree.Lines, bodySpan)

					break
				}
			}
		}
	}

	return out
}

func (r *coatResolver) followAlias(
	file coatFileTree, stmt int32, seen map[string]bool,
) (coatFileTree, int32) {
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

func (r *coatResolver) listCoatEntries(
	file coatFileTree, stmt int32, seen map[string]bool,
) []stmtEntry {
	var own []stmtEntry
	for child := range file.Tree.Children(stmt) {
		own = append(own, stmtEntry{file: file, stmt: child})
	}

	parentEntry, ok := findLastEntry(own, coatParentKey)
	if !ok || r.finder == nil {
		return own
	}

	parentCoat := entryValue(parentEntry)
	if parentCoat == "" || strings.EqualFold(parentCoat, coatNoParent) || seen[parentCoat] {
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
		if key == coatInstanceKey || (hasEmblems && r.isEmblemEntry(entry)) {
			continue
		}

		entry.writer = cmp.Or(entry.writer, parentCoat)
		inherited = append(inherited, entry)
	}

	return append(inherited, own...)
}

func (r *coatResolver) isEmblemEntry(entry stmtEntry) bool {
	role := entryKey(entry)

	return r.rules.Layers[role] != nil && role != layerRolePattern && role != layerRoleSub
}

func (r *coatResolver) resolveLayers(entries []stmtEntry, colors []layerColor) []Layer {
	var layers []Layer
	patternPath := ""
	if pattern, ok := findLastEntry(entries, layerRolePattern); ok {
		layer := r.makeLayer(pattern, colors)
		r.fillTexture(&layer, layerRolePattern, pattern)
		patternPath = layer.Path
		layers = append(layers, layer)
	}

	var subs []Layer
	for _, entry := range entries {
		role := entryKey(entry)
		switch {
		case r.rules.Layers[role] == nil || role == layerRolePattern:
		case role == layerRoleSub:
			subs = append(subs, r.resolveSub(entry, colors))
		default:
			layers = append(layers, r.resolveEmblem(entry, colors, patternPath))
		}
	}

	layers = append(layers, subs...)
	fillDrawOrder(layers)

	return layers
}

func (r *coatResolver) resolveEmblem(
	entry stmtEntry, coatColors []layerColor, patternPath string,
) Layer {
	const (
		textureKey = "texture"
		maskKey    = "mask"
	)

	children := childEntries(entry)
	colors := r.resolveColors(children, coatColors)
	layer := r.makeLayer(entry, colors)
	if textureStmt, ok := findLastEntry(children, textureKey); ok {
		r.fillTexture(&layer, layer.Role, textureStmt)
	}

	if maskStmt, ok := findLastEntry(children, maskKey); ok {
		r.fillMask(&layer, maskStmt, patternPath)
	}

	return layer
}

// resolveSub returns the layer of a sub: the coat its parent names, with the sub's own statements
// over it. A color neither writes is the coat's, and a sub within a sub is not drawn.
func (r *coatResolver) resolveSub(entry stmtEntry, coatColors []layerColor) Layer {
	entries := r.listCoatEntries(entry.file, entry.stmt, map[string]bool{})
	own := childEntries(entry)
	inherited := entries[:len(entries)-len(own)]
	colors := r.resolveColors(own, r.resolveColors(inherited, nil))
	for i := range colors {
		if colors[i].Color == nil && i < len(coatColors) {
			colors[i] = coatColors[i]
		}
	}

	layer := r.makeLayer(entry, nil)
	if parentEntry, ok := findLastEntry(own, coatParentKey); ok {
		layer.Texture = entryValue(parentEntry)
	}

	entries = slices.DeleteFunc(entries, func(entry stmtEntry) bool {
		return entryKey(entry) == layerRoleSub
	})
	layers := r.resolveLayers(entries, colors)
	sub := r.buildCoat(layer.Texture, entrySite(entry), "", 0, 0, layers, nil, false)
	layer.Sub = &sub

	return layer
}

func (r *coatResolver) makeLayer(entry stmtEntry, resolvedColors []layerColor) Layer {
	site := entrySite(entry)
	role := entryKey(entry)
	isOwn := site.File == r.rootSite.File &&
		r.rootSite.Span.Start <= site.Span.Start &&
		site.Span.End <= r.rootSite.Span.End

	var place workspace.Place
	var rng jomini.Range
	if r.finder != nil {
		place, _, rng = r.finder.LocateSite(site)
	}

	colors := make([]string, len(r.rules.ColorKeys)+1)
	colorNames := make([]string, len(r.rules.ColorKeys)+1)
	lists := []CoatList{}
	if role != layerRoleSub {
		colors[0] = fallbackCSSColor
		for i, slot := range resolvedColors {
			if i >= len(r.rules.ColorKeys) {
				break
			}

			colorNames[i+1] = slot.Name
			if slot.Color != nil {
				colors[i+1] = slot.Color.ToCSS()
			}

			if slot.List != nil && len(slot.List.Options) > 0 {
				lists = append(lists, *slot.List)
			}
		}
	}

	layer := Layer{
		Role:         role,
		IsEmblem:     role != layerRolePattern && role != layerRoleSub,
		Writer:       entry.writer,
		Regions:      []int{},
		MaskChannels: []string{},
		Colors:       colors,
		ColorNames:   colorNames,
		Lists:        lists,
		Inputs:       layerInputs(r.rules, role),
		Instances:    []Instance{},
		Range:        rng,
		Place:        place,
		site:         site,
		isOwn:        isOwn,
	}

	rules := r.rules.Layers[role]
	if rules == nil {
		return layer
	}

	if rules.Instance.PositionKey != "" {
		layer.Instances = r.resolveInstances(childEntries(entry), rules.Instance)
	}

	if len(rules.Blends) == 0 {
		return layer
	}

	layer.Recolor = r.buildRecolor(role, rules, resolvedColors)

	return layer
}

func (r *coatResolver) buildRecolor(
	role string, rules *layerRules, colors []layerColor,
) *Recolor {
	slotCSS := func(key string) string {
		position := slices.Index(r.rules.ColorKeys, key)
		if position < 0 || position >= len(colors) || colors[position].Color == nil {
			return ""
		}

		return colors[position].Color.ToCSS()
	}

	start := ""
	if role == layerRolePattern {
		start = fallbackCSSColor
	}

	if base := slotCSS(rules.BaseColor); base != "" {
		start = base
	}

	blends := make([]ChannelColor, len(rules.Blends))
	for i, blend := range rules.Blends {
		blends[i] = ChannelColor{Channel: blend.Channel, Color: slotCSS(blend.ColorKey)}
	}

	var overlay ChannelWeight
	if rules.Overlay != nil {
		overlay = *rules.Overlay
	}

	return &Recolor{
		Start:   start,
		Blends:  blends,
		Overlay: overlay,
		Alpha:   rules.AlphaChannel,
	}
}

func (r *coatResolver) resolveColors(entries []stmtEntry, coatColors []layerColor) []layerColor {
	colors := make([]layerColor, len(r.rules.ColorKeys))
	copy(colors, coatColors)
	for i, key := range r.rules.ColorKeys {
		colors[i].List = nil
		stmt, ok := findLastEntry(entries, key)
		if !ok {
			continue
		}

		pickedEntry, list := r.pickValue(stmt)
		color := r.resolveColor(pickedEntry, coatColors)
		color.List = list
		colors[i] = color
	}

	return colors
}

func (r *coatResolver) resolveColor(entry stmtEntry, coatColors []layerColor) layerColor {
	if entry.file.Tree == nil || entry.stmt <= 0 {
		return layerColor{}
	}

	if entry.file.Tree.Statements[entry.stmt].IsBlock() {
		if parsed, ok := jomini.ToColor(entry.file.Tree, entry.stmt); ok {
			return layerColor{Color: &parsed}
		}

		return layerColor{}
	}

	label := entryValue(entry)
	if label == "" {
		return layerColor{}
	}

	slot := slices.IndexFunc(r.rules.ColorKeys, func(key string) bool {
		return strings.EqualFold(key, label)
	})
	if slot >= 0 && slot < len(coatColors) {
		return coatColors[slot]
	}

	color := layerColor{Name: label}
	if r.finder != nil {
		if resolved, ok := r.finder.Color(label); ok {
			color.Color = &resolved
		}
	}

	return color
}

func (r *coatResolver) fillTexture(layer *Layer, role string, entry stmtEntry) {
	pickedEntry, list := r.pickValue(entry)
	label := ""
	if pickedEntry.file.Tree != nil && pickedEntry.stmt > 0 {
		label = entryValue(pickedEntry)
	}

	layer.Texture = label
	if list != nil {
		if len(list.Options) == 0 {
			layer.Texture = missingListMark + list.Key
		} else {
			layer.Lists = append([]CoatList{*list}, layer.Lists...)
		}
	}

	if label == "" || r.finder == nil {
		return
	}

	if folder := lang.CoatTextureFolders[role]; folder != "" {
		if texturePath, ok := r.finder.Texture(folder + "/" + label); ok {
			layer.Path = texturePath

			return
		}
	}

	if strings.Contains(label, "/") {
		if texturePath, ok := r.finder.Texture(label); ok {
			layer.Path = texturePath
		}
	}
}

func (r *coatResolver) pickValue(entry stmtEntry) (stmtEntry, *CoatList) {
	cur := entry.file.Tree.Statements[entry.stmt]
	if entry.file.Tree.Unquoted(cur.Tag) != coatListTag {
		return entry, nil
	}

	site := entrySite(entry)
	listKey := entryValue(entry)
	listID := ""
	if r.finder != nil {
		listID = r.finder.FormatListID(site)
	}

	list := &CoatList{ID: listID, Key: listKey, site: site}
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

func (r *coatResolver) heaviestOption(entries []stmtEntry, seen map[string]bool) stmtEntry {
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

func (r *coatResolver) listOptions(entries []stmtEntry, seen map[string]bool, options *[]stmtEntry) {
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

func (r *coatResolver) fillMask(layer *Layer, entry stmtEntry, patternPath string) {
	span := entry.file.Tree.Statements[entry.stmt].Span
	var numbers []int
	var channels []string
	for _, number := range coatNumbers(entry) {
		slot := int(number)
		numbers = append(numbers, slot)
		if position := slot - 1; position >= 0 && position < len(r.rules.MaskChannels) {
			channels = append(channels, r.rules.MaskChannels[position])
		}
	}

	if len(numbers) == 0 {
		channels = slices.Clone(r.rules.MaskChannels)
	}

	layer.Mask = patternPath
	if numbers != nil {
		layer.Regions = numbers
	}

	if patternPath != "" && channels != nil {
		layer.MaskChannels = channels
	}

	if r.finder != nil {
		_, tree, _ := r.finder.LocateSite(layer.site)
		if tree != nil && !span.IsEmpty() && span.End <= len(tree.Src) {
			layer.MaskRange = jomini.ToRange(tree.Src, tree.Lines, span)
		}
	}
}

func (r *coatResolver) resolveSize() (int, int) {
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

func (r *coatResolver) resolveShading() *CoatOverlay {
	if r.rules.Shading == nil || r.finder == nil {
		return nil
	}

	texturePath, ok := r.finder.Texture(r.rules.Shading.Path)
	if !ok {
		return nil
	}

	shading := *r.rules.Shading
	shading.Path = texturePath

	return &shading
}

func (r *coatResolver) resolveInstances(entries []stmtEntry, defaults instanceRules) []Instance {
	var instances []Instance
	for _, child := range entries {
		if entryKey(child) == coatInstanceKey {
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

func (r *coatResolver) resolveInstance(entry stmtEntry, defaults instanceRules) Instance {
	site := entrySite(entry)
	var rng jomini.Range
	if r.finder != nil {
		_, _, rng = r.finder.LocateSite(site)
	}

	instance := Instance{
		site:     &site,
		Position: defaults.Position,
		Scale:    defaults.Scale,
		Depth:    defaults.Depth,
		Range:    rng,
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
		instance.Rank = i
	}
}

func layerInputs(rules coatRules, role string) map[string]string {
	layer := rules.Layers[role]
	if layer == nil {
		return map[string]string{}
	}

	inputs := map[string]string{}
	if role == layerRolePattern {
		inputs[role] = "texture"
	} else if role != layerRoleSub {
		inputs["texture"] = "texture"
		inputs["mask"] = "regions"
	}

	if len(layer.Blends) > 0 {
		for _, colorKey := range rules.ColorKeys {
			inputs[colorKey] = "color"
		}
	}

	if layer.Instance.PositionKey != "" {
		inputs[layer.Instance.PositionKey] = "pair"
		inputs["scale"] = "pair"
		if role != layerRoleSub {
			inputs["rotation"] = "number"
			inputs["depth"] = "number"
		}
	}

	return inputs
}

func childEntries(parent stmtEntry) []stmtEntry {
	var out []stmtEntry
	for child := range parent.file.Tree.Children(parent.stmt) {
		out = append(out, stmtEntry{file: parent.file, stmt: child, writer: parent.writer})
	}

	return out
}

func entrySite(entry stmtEntry) coatSite {
	return coatSite{File: entry.file.ID, Span: entry.file.Tree.Statements[entry.stmt].Span}
}

// entryKey returns an entry's key in lower case, since the game reads one in any case.
func entryKey(entry stmtEntry) string {
	return strings.ToLower(entry.file.Tree.Unquoted(entry.file.Tree.Statements[entry.stmt].Key))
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

type workspaceFinder struct {
	ws         *workspace.Workspace
	openPath   string
	openFolded string
	openFile   coatFileTree
	records    []lang.Record
	trees      map[int32]*jomini.Tree
}

func newWorkspaceFinder(
	ws *workspace.Workspace,
	openPath string,
	document lang.Document,
) *workspaceFinder {
	return &workspaceFinder{
		ws:         ws,
		openPath:   openPath,
		openFolded: files.FoldPath(openPath),
		openFile:   coatFileTree{ID: 0, Tree: document.Tree},
		records:    document.Records,
		trees:      map[int32]*jomini.Tree{0: document.Tree},
	}
}

func (f *workspaceFinder) Coat(key string) (coatFileTree, int32) {
	return f.lookupDefinition(lang.CoatDatabase, key)
}

func (f *workspaceFinder) List(key string) (coatFileTree, int32) {
	if fileTree, stmt := f.lookupDefinition(lang.TemplateListsDatabase, key); fileTree.Tree != nil && stmt > 0 {
		return fileTree, stmt
	}

	return f.lookupDefinition(lang.ColorListsDatabase, key)
}

func (f *workspaceFinder) Color(key string) (jomini.RGBA, bool) {
	fileTree, stmt := f.lookupDefinition(lang.NamedColorsDatabase, key)
	if fileTree.Tree == nil || stmt <= 0 {
		return jomini.RGBA{}, false
	}

	return jomini.ToColor(fileTree.Tree, stmt)
}

func (f *workspaceFinder) Texture(relativePath string) (string, bool) {
	return f.ws.Index.ResolveTexture(relativePath)
}

func (f *workspaceFinder) File(relativePath string) coatFileTree {
	loaded, _, ok := f.ws.Index.FindLoaded(relativePath)
	if !ok {
		return coatFileTree{}
	}

	pos, found := f.ws.Index.FindFile(loaded.Path)
	if !found {
		return coatFileTree{}
	}

	return f.fileTreeAt(pos)
}

func (f *workspaceFinder) lookupDefinition(database, key string) (coatFileTree, int32) {
	if stmt := f.findInOpenFile(database, key); stmt > 0 {
		return f.openFile, stmt
	}

	ref := lang.Reference{Database: database, Name: key}
	winner, ok := f.ws.Index.FindKept(f.ws.Schema, ref)
	if !ok {
		return coatFileTree{}, 0
	}

	fileTree := f.fileTreeAt(winner.Site.File)
	occ := f.ws.Index.Occurrence(winner.Site)
	if fileTree.Tree == nil || int(occ.Statement) >= len(fileTree.Tree.Statements) {
		return coatFileTree{}, 0
	}

	return fileTree, occ.Statement
}

func (f *workspaceFinder) findInOpenFile(database, key string) int32 {
	want := f.ws.Index.ToCaseless(database, key)
	for i := range slices.Backward(f.records) {
		record := &f.records[i]
		if definesOwn(record, database) && f.ws.Index.ToCaseless(database, record.Definition.Name) == want {
			return record.Definition.Statement
		}
	}

	return 0
}

func (f *workspaceFinder) fileTreeAt(pos int32) coatFileTree {
	file := f.ws.Index.Files[pos]
	if file.FoldedPath == f.openFolded {
		return f.openFile
	}

	id := pos + 1
	tree, ok := f.trees[id]
	if !ok {
		var err error
		tree, err = f.ws.LoadTree(file.Path)
		if err != nil {
			return coatFileTree{}
		}

		f.trees[id] = tree
	}

	return coatFileTree{ID: id, Tree: tree}
}

func (f *workspaceFinder) LocateSite(site coatSite) (workspace.Place, *jomini.Tree, jomini.Range) {
	filePath := f.openPath
	if site.File > 0 && int(site.File-1) < len(f.ws.Index.Files) {
		filePath = f.ws.Index.Files[site.File-1].Path
	}

	tree := f.trees[site.File]
	if tree == nil && site.File > 0 {
		tree = f.fileTreeAt(site.File - 1).Tree
	}

	var rng jomini.Range
	if tree != nil && !site.Span.IsEmpty() && site.Span.End <= len(tree.Src) {
		rng = jomini.ToRange(tree.Src, tree.Lines, site.Span)
	}

	return f.ws.Locate(filePath), tree, rng
}

func (f *workspaceFinder) FormatListID(site coatSite) string {
	place, tree, _ := f.LocateSite(site)
	stmt := -1
	if tree != nil {
		stmt = slices.IndexFunc(tree.Statements, func(current jomini.Statement) bool {
			return current.Span == site.Span
		})
	}

	return strconv.Itoa(stmt) + ":" + place.Path
}

func (f *workspaceFinder) parseListPicks(picks map[string]string) []coatListPick {
	var out []coatListPick
	for id, option := range picks {
		stmtText, filePath, _ := strings.Cut(id, ":")
		stmt, err := strconv.Atoi(stmtText)
		file := f.openFile
		if files.FoldPath(filePath) != f.openFolded {
			pos, ok := f.ws.Index.FindFile(filePath)
			if !ok {
				continue
			}

			file = f.fileTreeAt(pos)
		}

		if err != nil || stmt < 0 || file.Tree == nil || stmt >= len(file.Tree.Statements) {
			continue
		}

		out = append(out, coatListPick{
			Site:   coatSite{File: file.ID, Span: file.Tree.Statements[stmt].Span},
			Option: option,
		})
	}

	return out
}
