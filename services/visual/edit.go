package visual

import (
	"fmt"
	"os"
	"path"
	"slices"

	"paradox-modding-tools/internal/coat"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

// A CoatProperty is one property setting to write or delete on a coat, layer or instance block.
type CoatProperty struct {
	Block jomini.Range `json:"block"`
	Key   string       `json:"key"`
	Value string       `json:"value"`
}

// AddLayer returns the edits that insert a new layer of role into the coat named key in filePath
// at position among its resolved layers (0 being first).
func (s *Service) AddLayer(
	filePath, key, role string,
	position int,
) ([]editor.Edit, error) {
	ws, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	resolved := coat.Resolve(finder.openFile, defStmt, rules, nil, finder)
	if position < 0 || position > len(resolved.Layers) {
		return nil, fmt.Errorf("coat %s has no layer position %d", key, position)
	}

	var after *coat.Site
	if position > 0 {
		previous := resolved.Layers[position-1]
		if !previous.IsOwn {
			return nil, fmt.Errorf("layer %d comes from parent coat %s", position-1, previous.Writer)
		}

		after = &previous.Site
	}

	layerRole := coat.LayerRole(role)
	options := s.layerOptions(ws, rules, layerRole)
	edits, err := coat.AddLayer(finder.openFile, resolved.Site, rules, layerRole, after, options)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return editor.ToEdits(tree.Src, tree.Lines, edits), nil
}

// MoveLayer returns the edits that move the layer at source to target among the coat's layers.
func (s *Service) MoveLayer(
	filePath, key string,
	source, target int,
) ([]editor.Edit, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	resolved := coat.Resolve(finder.openFile, defStmt, rules, nil, finder)
	sourceLayer, err := ownLayerAt(resolved, source)
	if err != nil {
		return nil, err
	}

	targetLayer, err := ownLayerAt(resolved, target)
	if err != nil {
		return nil, err
	}

	if source == target {
		return []editor.Edit{}, nil
	}

	edits, err := coat.MoveLayer(finder.openFile, sourceLayer.Site, targetLayer.Site)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return editor.ToEdits(tree.Src, tree.Lines, edits), nil
}

// AddInstance returns the edits that append a new placement instance to the layer block at
// layerRange.
func (s *Service) AddInstance(filePath string, layerRange jomini.Range) ([]editor.Edit, error) {
	_, rules, fileTree, stmt, err := s.openStatement(filePath, layerRange, true)
	if err != nil {
		return nil, err
	}

	site := coat.Site{File: fileTree.ID, Span: fileTree.Tree.Statements[stmt].Span}
	edits, err := coat.AddInstances(fileTree, rules, []coat.Site{site})
	if err != nil {
		return nil, err
	}

	return editor.ToEdits(fileTree.Tree.Src, fileTree.Tree.Lines, edits), nil
}

// RemoveBlock returns the edits that delete the coat, layer or instance statement starting at
// blockRange.
func (s *Service) RemoveBlock(filePath string, blockRange jomini.Range) ([]editor.Edit, error) {
	_, _, fileTree, stmt, err := s.openStatement(filePath, blockRange, false)
	if err != nil {
		return nil, err
	}

	site := coat.Site{File: fileTree.ID, Span: fileTree.Tree.Statements[stmt].Span}
	edits, err := coat.DeleteBlocks(fileTree, []coat.Site{site})
	if err != nil {
		return nil, err
	}

	return editor.ToEdits(fileTree.Tree.Src, fileTree.Tree.Lines, edits), nil
}

// EditProperties returns the edits that set or delete each property on its block in filePath.
func (s *Service) EditProperties(
	filePath string,
	properties []CoatProperty,
) ([]editor.Edit, error) {
	if len(properties) == 0 {
		return []editor.Edit{}, nil
	}

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	rules, ok := coat.LookupRules(ws.Game.ID)
	if !ok {
		return nil, fmt.Errorf("%s has no coat-of-arms rules", ws.Game.Name)
	}

	tree, err := ws.LoadTree(filePath)
	if err != nil {
		return nil, err
	}

	fileTree := coat.FileTree{ID: 0, Tree: tree}
	coatProps := make([]coat.Property, len(properties))
	for i, prop := range properties {
		stmt, err := lookupRangeStatement(tree, filePath, prop.Block, true)
		if err != nil {
			return nil, err
		}

		coatProps[i] = coat.Property{
			Site: coat.Site{File: fileTree.ID, Span: tree.Statements[stmt].Span},
			Key:  prop.Key,
			Raw:  prop.Value,
		}
	}

	edits, err := coat.SetProperties(fileTree, rules, coatProps)
	if err != nil {
		return nil, err
	}

	return editor.ToEdits(tree.Src, tree.Lines, edits), nil
}

// PasteCoat returns the edits that replace the coat named key in filePath with validated coat
// script while preserving its key.
func (s *Service) PasteCoat(filePath, key, script string) ([]editor.Edit, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	site := coat.Site{
		File: finder.openFile.ID,
		Span: finder.openFile.Tree.Statements[defStmt].Span,
	}
	edits, err := coat.Paste(finder.openFile, site, rules, script)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return editor.ToEdits(tree.Src, tree.Lines, edits), nil
}

// ReadCoatScript returns the script inside the braces of the coat named key in filePath, as the
// game's own coat designer pastes it.
func (s *Service) ReadCoatScript(filePath, key string) (string, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return "", err
	}

	return coat.Resolve(finder.openFile, defStmt, rules, nil, finder).Script, nil
}

// CreateCoatFile writes a new coat-of-arms file in modID from label and optional coat script, and
// returns its workspace place.
func (s *Service) CreateCoatFile(modID, label, script string) (workspace.Place, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return workspace.Place{}, err
	}

	rules, ok := coat.LookupRules(ws.Game.ID)
	if !ok {
		return workspace.Place{}, fmt.Errorf("%s has no coat-of-arms rules", ws.Game.Name)
	}

	patterns := s.layerOptions(ws, rules, coat.RolePattern)
	slug, text, err := coat.Build(rules, label, script, patterns)
	if err != nil {
		return workspace.Place{}, err
	}

	return s.writeCoatFile(ws, modID, slug, text)
}

// CopyCoat copies the coat named key in filePath into a new coat-of-arms file in modID and returns
// its workspace place.
func (s *Service) CopyCoat(filePath, key, modID string) (workspace.Place, error) {
	ws, finder, _, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return workspace.Place{}, err
	}

	site := coat.Site{
		File: finder.openFile.ID,
		Span: finder.openFile.Tree.Statements[defStmt].Span,
	}
	text, err := coat.Text(finder.openFile, site)
	if err != nil {
		return workspace.Place{}, err
	}

	return s.writeCoatFile(ws, modID, files.ToSlug(key), text)
}

func (s *Service) writeCoatFile(
	ws *workspace.Workspace,
	modID, slug, text string,
) (workspace.Place, error) {
	mod, ok := s.Workspace.LookupMod(modID)
	folder := findCoatFolder(ws)
	if !ok || folder == "" || slug == "" {
		return workspace.Place{}, fmt.Errorf("mod %s cannot hold coat %s", modID, slug)
	}

	target := files.Join(mod.Folder, folder+"/"+slug+".txt")
	if _, err := os.Stat(target); err == nil {
		return workspace.Place{}, fmt.Errorf("%s exists already", target)
	}

	err := s.Workspace.Write(target, files.Text{
		Text:     text,
		Encoding: files.EncodingUTF8BOM,
	})
	if err != nil {
		return workspace.Place{}, err
	}

	opened, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return ws.Locate(target), nil
	}

	return opened.Locate(target), nil
}

func findCoatFolder(ws *workspace.Workspace) string {
	for _, site := range ws.Index.ListDefinitions(lang.CoatDatabase) {
		file := ws.Index.File(site)
		if file.Origin == files.OriginVanilla {
			return path.Dir(file.RelativePath)
		}
	}

	folder := editor.DatabaseFolder(ws.Schema.Databases[lang.CoatDatabase])
	if folder == "" {
		return ""
	}

	if len(ws.Game.Stages) > 0 {
		for _, file := range ws.Install.Files {
			if file.StageRelativePath() != file.RelativePath &&
				path.Dir(file.StageRelativePath()) == folder {
				return path.Dir(file.RelativePath)
			}
		}
	}

	return folder
}

func (s *Service) layerOptions(
	ws *workspace.Workspace,
	rules coat.Rules,
	role coat.LayerRole,
) []string {
	if role == coat.RoleSub {
		var keys []string
		for _, winner := range ws.Index.ListKept(ws.Schema, lang.CoatDatabase) {
			keys = append(keys, ws.Index.ToReference(winner.Site).Name)
		}

		slices.Sort(keys)

		return keys
	}

	layerRules := rules.Layers[role]
	if layerRules == nil || layerRules.TextureFolder == "" {
		return nil
	}

	images := listFolderImages(ws, layerRules.TextureFolder)
	labels := make([]string, len(images))
	for i, image := range images {
		labels[i] = image.Label
	}

	return labels
}

func ownLayerAt(resolved coat.Coat, position int) (coat.Layer, error) {
	if position < 0 || position >= len(resolved.Layers) {
		return coat.Layer{}, fmt.Errorf("coat %s has no layer %d", resolved.Key, position)
	}

	layer := resolved.Layers[position]
	if !layer.IsOwn {
		return coat.Layer{}, fmt.Errorf("layer %d comes from parent coat %s", position, layer.Writer)
	}

	return layer, nil
}

func (s *Service) openStatement(
	filePath string,
	rng jomini.Range,
	mustBeBlock bool,
) (*workspace.Workspace, coat.Rules, coat.FileTree, int32, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, coat.Rules{}, coat.FileTree{}, 0, err
	}

	rules, ok := coat.LookupRules(ws.Game.ID)
	if !ok {
		return nil, coat.Rules{}, coat.FileTree{}, 0, fmt.Errorf("%s has no coat-of-arms rules", ws.Game.Name)
	}

	tree, err := ws.LoadTree(filePath)
	if err != nil {
		return nil, coat.Rules{}, coat.FileTree{}, 0, err
	}

	stmt, err := lookupRangeStatement(tree, filePath, rng, mustBeBlock)
	if err != nil {
		return nil, coat.Rules{}, coat.FileTree{}, 0, err
	}

	return ws, rules, coat.FileTree{ID: 0, Tree: tree}, stmt, nil
}

func lookupRangeStatement(
	tree *jomini.Tree,
	filePath string,
	rng jomini.Range,
	mustBeBlock bool,
) (int32, error) {
	offset := jomini.ToOffset(tree.Src, tree.Lines, rng.StartLine, rng.StartColumn)
	stmt, ok := tree.LookupStatement(offset)
	if !ok {
		return 0, fmt.Errorf("no statement starts at line %d, column %d of %s",
			rng.StartLine, rng.StartColumn, filePath)
	}

	if mustBeBlock && !tree.Statements[stmt].IsBlock() {
		return 0, fmt.Errorf("statement at line %d, column %d of %s is not a block",
			rng.StartLine, rng.StartColumn, filePath)
	}

	return stmt, nil
}
