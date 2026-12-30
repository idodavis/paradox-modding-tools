package visual

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/coat"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

const (
	fallbackCSSColor = "rgba(0, 0, 0, 0)"
	missingListMark  = "missing:"
)

// An Instance is one resolved placement of a coat layer on the field.
type Instance struct {
	Position [2]float64   `json:"position"`
	Scale    [2]float64   `json:"scale"`
	Rotation float64      `json:"rotation"`
	Depth    float64      `json:"depth"`
	Rank     int          `json:"rank"`
	Range    jomini.Range `json:"range"`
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
}

// ResolveCoat resolves the coat named key in filePath using optional list picks keyed by list ID.
func (s *Service) ResolveCoat(filePath, key string, picks map[string]string) (Coat, error) {
	ws, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return Coat{}, err
	}

	resolved := coat.Resolve(finder.openFile, defStmt, rules, finder.parseListPicks(picks), finder)

	return finder.toVisualCoat(ws, rules, resolved, true), nil
}

func (s *Service) openCoat(
	filePath, key string,
) (*workspace.Workspace, *workspaceFinder, coat.Rules, int32, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, nil, coat.Rules{}, 0, err
	}

	rules, ok := coat.LookupRules(ws.Game.ID)
	if !ok {
		return nil, nil, coat.Rules{}, 0, fmt.Errorf("%s has no coat-of-arms rules", ws.Game.Name)
	}

	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, nil, coat.Rules{}, 0, err
	}

	defStmt := findCoatStatement(ws, document, key)
	if defStmt <= 0 {
		return nil, nil, coat.Rules{}, 0, fmt.Errorf("%s does not define coat %s", filePath, key)
	}

	finder := newWorkspaceFinder(ws, filePath, document.Tree)

	return ws, finder, rules, defStmt, nil
}

func findCoatStatement(ws *workspace.Workspace, document lang.Document, key string) int32 {
	want := ws.Index.ToCaseless(lang.CoatDatabase, key)
	var found int32
	for _, record := range document.Records {
		def := record.Definition
		if !record.Defines || def.Local || !def.IsOwn() || def.Database != lang.CoatDatabase {
			continue
		}

		if ws.Index.ToCaseless(lang.CoatDatabase, def.Name) == want {
			found = def.Statement
		}
	}

	return found
}

type workspaceFinder struct {
	ws         *workspace.Workspace
	modIndex   *index.Index
	openPath   string
	openFolded string
	openFile   coat.FileTree
	trees      map[int32]*jomini.Tree
}

func newWorkspaceFinder(
	ws *workspace.Workspace,
	openPath string,
	openTree *jomini.Tree,
) *workspaceFinder {
	place := ws.Locate(openPath)
	narrowed := ws.Index
	if place.Origin != "" && place.Origin != files.OriginVanilla {
		narrowed = ws.Index.Narrow(append([]string{place.Origin}, ws.ListDependencies(place.Origin)...))
	}

	return &workspaceFinder{
		ws:         ws,
		modIndex:   narrowed,
		openPath:   openPath,
		openFolded: files.FoldPath(openPath),
		openFile:   coat.FileTree{ID: 0, Tree: openTree},
		trees:      map[int32]*jomini.Tree{0: openTree},
	}
}

func (f *workspaceFinder) Coat(key string) (coat.FileTree, int32) {
	return f.lookupDefinition(lang.CoatDatabase, key)
}

func (f *workspaceFinder) List(key string) (coat.FileTree, int32) {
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
	return f.modIndex.ResolveTexture(relativePath)
}

func (f *workspaceFinder) File(relativePath string) coat.FileTree {
	loaded, _, ok := f.modIndex.FindLoaded(relativePath)
	if !ok {
		return coat.FileTree{}
	}

	pos, found := f.modIndex.FindFile(loaded.Path)
	if !found {
		return coat.FileTree{}
	}

	return f.fileTreeAt(pos)
}

func (f *workspaceFinder) lookupDefinition(database, key string) (coat.FileTree, int32) {
	if stmt := f.findInOpenFile(database, key); stmt > 0 {
		return f.openFile, stmt
	}

	ref := lang.Reference{Database: database, Name: key}
	winner, ok := f.modIndex.FindKept(f.ws.Schema, ref)
	if !ok {
		return coat.FileTree{}, 0
	}

	fileTree := f.fileTreeAt(winner.Site.File)
	occ := f.modIndex.Occurrence(winner.Site)
	if fileTree.Tree == nil || int(occ.Statement) >= len(fileTree.Tree.Statements) {
		return coat.FileTree{}, 0
	}

	return fileTree, occ.Statement
}

func (f *workspaceFinder) findInOpenFile(database, key string) int32 {
	document, err := f.ws.WalkDocument(f.openPath)
	if err != nil {
		return 0
	}

	want := f.modIndex.ToCaseless(database, key)
	var found int32
	for _, record := range document.Records {
		def := record.Definition
		if record.Defines && !def.Local && def.IsOwn() && def.Database == database &&
			f.modIndex.ToCaseless(database, def.Name) == want {
			found = def.Statement
		}
	}

	return found
}

func (f *workspaceFinder) fileTreeAt(pos int32) coat.FileTree {
	file := f.modIndex.Files[pos]
	if file.FoldedPath == f.openFolded {
		return f.openFile
	}

	id := pos + 1
	tree, ok := f.trees[id]
	if !ok {
		var err error
		tree, err = f.ws.LoadTree(file.Path)
		if err != nil {
			return coat.FileTree{}
		}

		f.trees[id] = tree
	}

	return coat.FileTree{ID: id, Tree: tree}
}

func (f *workspaceFinder) locateSite(site coat.Site) (workspace.Place, *jomini.Tree, jomini.Range) {
	filePath := f.openPath
	if site.File > 0 && int(site.File-1) < len(f.modIndex.Files) {
		filePath = f.modIndex.Files[site.File-1].Path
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

func (f *workspaceFinder) toVisualCoat(
	ws *workspace.Workspace,
	rules coat.Rules,
	src coat.Coat,
	topLevel bool,
) Coat {
	place, tree, rng := f.locateSite(src.Site)
	regions := make([]int, len(rules.MaskChannels))
	for i := range regions {
		regions[i] = i + 1
	}

	out := Coat{
		Key:       src.Key,
		Layers:    make([]Layer, len(src.Layers)),
		Range:     rng,
		Place:     place,
		Width:     src.Width,
		Height:    src.Height,
		Regions:   regions,
		ColorKeys: slices.Clone(rules.ColorKeys),
	}

	if topLevel && tree != nil {
		if stmt := tree.FindStatement(src.Site.Span.Start); stmt > 0 {
			for cur := stmt; cur > 0; cur = tree.Statements[cur].Parent {
				if tree.Statements[cur].Span == src.Site.Span && tree.Statements[cur].IsBlock() {
					block := tree.Statements[cur].Block
					bodySpan := jomini.Span{Start: block.Start + 1, End: block.End - 1}
					out.Body = jomini.ToRange(tree.Src, tree.Lines, bodySpan)

					break
				}
			}
		}
	}

	if src.Shading != nil {
		out.Shading = &CoatOverlay{
			Path: src.Shading.TexturePath,
			Overlay: ChannelWeight{
				Channel:  src.Shading.Overlay.Channel,
				Strength: src.Shading.Overlay.Weight,
			},
			Grain: ChannelWeight{
				Channel:  src.Shading.Grain.Channel,
				Strength: src.Shading.Grain.Weight,
			},
		}
	}

	for i, layer := range src.Layers {
		out.Layers[i] = f.toVisualLayer(ws, rules, layer)
	}

	return out
}

func (f *workspaceFinder) toVisualLayer(
	ws *workspace.Workspace,
	rules coat.Rules,
	src coat.Layer,
) Layer {
	place, tree, rng := f.locateSite(src.Site)
	isEmblem := src.Role != coat.RolePattern && src.Role != coat.RoleSub

	textureName := src.Texture.Name
	lists := []CoatList{}
	if src.Texture.List != nil {
		if len(src.Texture.List.Options) == 0 {
			textureName = missingListMark + src.Texture.List.Key
		} else {
			lists = append(lists, f.toVisualList(*src.Texture.List))
		}
	}

	colors := make([]string, len(rules.ColorKeys)+1)
	colorNames := make([]string, len(rules.ColorKeys)+1)
	if src.Role != coat.RoleSub {
		colors[0] = fallbackCSSColor
		for i, slot := range src.Colors {
			if i >= len(rules.ColorKeys) {
				break
			}

			colorNames[i+1] = slot.Name
			if slot.Color != nil {
				colors[i+1] = slot.Color.ToCSS()
			}

			if slot.List != nil && len(slot.List.Options) > 0 {
				lists = append(lists, f.toVisualList(*slot.List))
			}
		}
	}

	out := Layer{
		Role:         string(src.Role),
		Texture:      textureName,
		Path:         src.Texture.Path,
		IsEmblem:     isEmblem,
		Writer:       src.Writer,
		Regions:      []int{},
		MaskChannels: []string{},
		Colors:       colors,
		ColorNames:   colorNames,
		Recolor:      toVisualRecolor(src.Role, src.Recolor),
		Lists:        lists,
		Inputs:       layerInputs(rules, src.Role),
		Instances:    make([]Instance, len(src.Instances)),
		Range:        rng,
		Place:        place,
	}

	if src.Mask != nil {
		out.Mask = src.Mask.TexturePath
		out.Regions = slices.Clone(src.Mask.Numbers)
		if out.Regions == nil {
			out.Regions = []int{}
		}

		if out.Mask != "" {
			out.MaskChannels = slices.Clone(src.Mask.Channels)
		}

		if tree != nil && !src.Mask.Span.IsEmpty() && src.Mask.Span.End <= len(tree.Src) {
			out.MaskRange = jomini.ToRange(tree.Src, tree.Lines, src.Mask.Span)
		}
	}

	for i, inst := range src.Instances {
		var instRange jomini.Range
		if inst.Site != nil {
			_, _, instRange = f.locateSite(*inst.Site)
		}

		out.Instances[i] = Instance{
			Position: inst.Position,
			Scale:    inst.Scale,
			Rotation: inst.Rotation,
			Depth:    inst.Depth,
			Rank:     inst.DrawOrder,
			Range:    instRange,
		}
	}

	if src.Coat != nil {
		out.Texture = src.Coat.Key
		sub := f.toVisualCoat(ws, rules, *src.Coat, false)
		out.Sub = &sub
	}

	return out
}

func toVisualRecolor(role coat.LayerRole, src *coat.Recolor) *Recolor {
	if src == nil {
		return nil
	}

	start := fallbackCSSColor
	if role != coat.RolePattern {
		start = ""
	}

	if src.Base != nil {
		start = src.Base.ToCSS()
	}

	blends := make([]ChannelColor, len(src.Blends))
	for i, blend := range src.Blends {
		css := ""
		if blend.Color != nil {
			css = blend.Color.ToCSS()
		}

		blends[i] = ChannelColor{Channel: blend.Channel, Color: css}
	}

	var overlay ChannelWeight
	if src.Overlay != nil {
		overlay = ChannelWeight{Channel: src.Overlay.Channel, Strength: src.Overlay.Weight}
	}

	return &Recolor{
		Start:   start,
		Blends:  blends,
		Overlay: overlay,
		Alpha:   src.AlphaChannel,
	}
}

func layerInputs(rules coat.Rules, role coat.LayerRole) map[string]string {
	layerRules := rules.Layers[role]
	if layerRules == nil {
		return map[string]string{}
	}

	inputs := map[string]string{}
	if role == coat.RolePattern {
		inputs[string(role)] = "texture"
	} else if role != coat.RoleSub {
		inputs["texture"] = "texture"
		inputs["mask"] = "regions"
	}

	if len(layerRules.Blends) > 0 {
		for _, colorKey := range rules.ColorKeys {
			inputs[colorKey] = "color"
		}
	}

	if layerRules.Instance.PositionKey != "" {
		inputs[layerRules.Instance.PositionKey] = "pair"
		inputs["scale"] = "pair"
		if role != coat.RoleSub {
			inputs["rotation"] = "number"
			inputs["depth"] = "number"
		}
	}

	return inputs
}

func (f *workspaceFinder) toVisualList(list coat.List) CoatList {
	return CoatList{
		ID:      f.formatListID(list.Site),
		Key:     list.Key,
		Options: slices.Clone(list.Options),
		Picked:  list.Picked,
	}
}

// formatListID names a list by its file and its statement, which stay the same while the text
// before it is edited.
func (f *workspaceFinder) formatListID(site coat.Site) string {
	place, tree, _ := f.locateSite(site)
	stmt := -1
	if tree != nil {
		stmt = slices.IndexFunc(tree.Statements, func(current jomini.Statement) bool {
			return current.Span == site.Span
		})
	}

	return strconv.Itoa(stmt) + ":" + place.Path
}

func (f *workspaceFinder) parseListPicks(picks map[string]string) []coat.ListPick {
	var out []coat.ListPick
	for id, option := range picks {
		stmtText, filePath, _ := strings.Cut(id, ":")
		stmt, err := strconv.Atoi(stmtText)
		file := f.openFile
		if files.FoldPath(filePath) != f.openFolded {
			pos, ok := f.modIndex.FindFile(filePath)
			if !ok {
				continue
			}

			file = f.fileTreeAt(pos)
		}

		if err != nil || stmt < 0 || file.Tree == nil || stmt >= len(file.Tree.Statements) {
			continue
		}

		out = append(out, coat.ListPick{
			Site:   coat.Site{File: file.ID, Span: file.Tree.Statements[stmt].Span},
			Option: option,
		})
	}

	return out
}
