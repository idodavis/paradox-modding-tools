package visual

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

// A CoatProperty is one property setting to write or delete on a coat, layer or instance block.
type CoatProperty struct {
	Block jomini.Range `json:"block"`
	Key   string       `json:"key"`
	Value string       `json:"value"`
}

type coatPropertyEdit struct {
	Site    coatSite
	Key     string
	Text    string
	Raw     string
	Color   *jomini.RGBA
	Number  *float64
	Numbers []float64
}

// AddLayer returns the edits that insert a new layer of role into the coat named key in filePath
// at position among its resolved layers (0 being first).
func (s *Service) AddLayer(
	filePath, key, role string,
	position int,
) ([]workspace.Edit, error) {
	ws, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	resolved := resolveCoat(finder.openFile, defStmt, rules, nil, finder)
	if position < 0 || position > len(resolved.Layers) {
		return nil, fmt.Errorf("coat %s has no layer position %d", key, position)
	}

	var after *coatSite
	if position > 0 {
		previous := resolved.Layers[position-1]
		if !previous.isOwn {
			return nil, fmt.Errorf("layer %d comes from parent coat %s", position-1, previous.Writer)
		}

		after = &previous.site
	}

	options := s.layerOptions(ws, role)
	edits, err := addCoatLayer(finder.openFile, resolved.site, rules, role, after, options)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return workspace.ToEdits(tree.Src, tree.Lines, edits), nil
}

// MoveLayer returns the edits that move the layer at source to target among the coat's layers.
func (s *Service) MoveLayer(
	filePath, key string,
	source, target int,
) ([]workspace.Edit, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	resolved := resolveCoat(finder.openFile, defStmt, rules, nil, finder)
	sourceLayer, err := ownLayerAt(resolved, source)
	if err != nil {
		return nil, err
	}

	targetLayer, err := ownLayerAt(resolved, target)
	if err != nil {
		return nil, err
	}

	if source == target {
		return []workspace.Edit{}, nil
	}

	edits, err := moveCoatLayer(finder.openFile, sourceLayer.site, targetLayer.site)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return workspace.ToEdits(tree.Src, tree.Lines, edits), nil
}

// AddInstance returns the edits that append a new placement instance to the layer block at
// layerRange.
func (s *Service) AddInstance(filePath string, layerRange jomini.Range) ([]workspace.Edit, error) {
	_, rules, fileTree, stmt, err := s.openStatement(filePath, layerRange, true)
	if err != nil {
		return nil, err
	}

	site := coatSite{File: fileTree.ID, Span: fileTree.Tree.Statements[stmt].Span}
	edits, err := addCoatInstances(fileTree, rules, []coatSite{site})
	if err != nil {
		return nil, err
	}

	return workspace.ToEdits(fileTree.Tree.Src, fileTree.Tree.Lines, edits), nil
}

// RemoveBlock returns the edits that delete the coat, layer or instance statement starting at
// blockRange.
func (s *Service) RemoveBlock(filePath string, blockRange jomini.Range) ([]workspace.Edit, error) {
	_, _, fileTree, stmt, err := s.openStatement(filePath, blockRange, false)
	if err != nil {
		return nil, err
	}

	site := coatSite{File: fileTree.ID, Span: fileTree.Tree.Statements[stmt].Span}
	edits, err := deleteCoatBlocks(fileTree, []coatSite{site})
	if err != nil {
		return nil, err
	}

	return workspace.ToEdits(fileTree.Tree.Src, fileTree.Tree.Lines, edits), nil
}

// EditProperties returns the edits that set or delete each property on its block in filePath.
func (s *Service) EditProperties(
	filePath string,
	properties []CoatProperty,
) ([]workspace.Edit, error) {
	if len(properties) == 0 {
		return []workspace.Edit{}, nil
	}

	ws, rules, err := s.openCoatRules(filePath)
	if err != nil {
		return nil, err
	}

	tree, err := ws.LoadTree(filePath)
	if err != nil {
		return nil, err
	}

	fileTree := coatFileTree{ID: 0, Tree: tree}
	coatProps := make([]coatPropertyEdit, len(properties))
	for i, prop := range properties {
		stmt, err := lookupRangeStatement(tree, filePath, prop.Block, true)
		if err != nil {
			return nil, err
		}

		coatProps[i] = coatPropertyEdit{
			Site: coatSite{File: fileTree.ID, Span: tree.Statements[stmt].Span},
			Key:  prop.Key,
			Raw:  prop.Value,
		}
	}

	edits, err := setCoatProperties(fileTree, rules, coatProps)
	if err != nil {
		return nil, err
	}

	return workspace.ToEdits(tree.Src, tree.Lines, edits), nil
}

// PasteCoat returns the edits that replace the coat named key in filePath with validated coat
// script while preserving its key.
func (s *Service) PasteCoat(filePath, key, script string) ([]workspace.Edit, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return nil, err
	}

	site := coatSite{
		File: finder.openFile.ID,
		Span: finder.openFile.Tree.Statements[defStmt].Span,
	}
	edits, err := pasteCoat(finder.openFile, site, rules, script)
	if err != nil {
		return nil, err
	}

	tree := finder.openFile.Tree

	return workspace.ToEdits(tree.Src, tree.Lines, edits), nil
}

// ReadCoatScript returns the script inside the braces of the coat named key in filePath, as the
// game's own coat designer pastes it.
func (s *Service) ReadCoatScript(filePath, key string) (string, error) {
	_, finder, rules, defStmt, err := s.openCoat(filePath, key)
	if err != nil {
		return "", err
	}

	return resolveCoat(finder.openFile, defStmt, rules, nil, finder).script, nil
}

// CreateCoatFile writes a new coat-of-arms file in modID from label and optional coat script, and
// returns its workspace place.
func (s *Service) CreateCoatFile(modID, label, script string) (workspace.Place, error) {
	ws, rules, err := s.openCoatRules("")
	if err != nil {
		return workspace.Place{}, err
	}

	patterns := s.layerOptions(ws, layerRolePattern)
	slug, text, err := buildCoat(rules, label, script, patterns)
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

	site := coatSite{
		File: finder.openFile.ID,
		Span: finder.openFile.Tree.Statements[defStmt].Span,
	}
	text, err := coatText(finder.openFile, site)
	if err != nil {
		return workspace.Place{}, err
	}

	return s.writeCoatFile(ws, modID, files.ToSlug(key), text)
}

func (s *Service) writeCoatFile(
	ws *workspace.Workspace,
	modID, slug, text string,
) (workspace.Place, error) {
	mod, err := s.Workspace.LookupMod(modID)
	if err != nil {
		return workspace.Place{}, err
	}

	folder := findCoatFolder(ws)
	if folder == "" || slug == "" {
		return workspace.Place{}, fmt.Errorf("mod %s cannot hold coat %s", modID, slug)
	}

	target := files.Join(mod.Folder, folder+"/"+slug+".txt")
	if _, err := os.Stat(target); err == nil {
		return workspace.Place{}, fmt.Errorf("%s exists already", target)
	}

	_, err = s.Workspace.Write(target, files.Text{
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
		if file.Origin == game.OriginVanilla {
			return path.Dir(file.RelativePath)
		}
	}

	folder := lang.DatabaseFolder(ws.Schema.Databases[lang.CoatDatabase])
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

func (s *Service) layerOptions(ws *workspace.Workspace, role string) []string {
	if role == layerRoleSub {
		var keys []string
		for _, winner := range ws.Index.ListKept(ws.Schema, lang.CoatDatabase) {
			keys = append(keys, ws.Index.ToReference(winner.Site).Name)
		}

		slices.Sort(keys)

		return keys
	}

	folder := lang.CoatTextureFolders[role]
	if folder == "" {
		return nil
	}

	images := listFolderImages(ws, folder)
	labels := make([]string, len(images))
	for i, image := range images {
		labels[i] = image.Label
	}

	return labels
}

func ownLayerAt(resolved Coat, position int) (Layer, error) {
	if position < 0 || position >= len(resolved.Layers) {
		return Layer{}, fmt.Errorf("coat %s has no layer %d", resolved.Key, position)
	}

	layer := resolved.Layers[position]
	if !layer.isOwn {
		return Layer{}, fmt.Errorf("layer %d comes from parent coat %s", position, layer.Writer)
	}

	return layer, nil
}

func (s *Service) openStatement(
	filePath string,
	rng jomini.Range,
	mustBeBlock bool,
) (*workspace.Workspace, coatRules, coatFileTree, int32, error) {
	ws, rules, err := s.openCoatRules(filePath)
	if err != nil {
		return nil, coatRules{}, coatFileTree{}, 0, err
	}

	tree, err := ws.LoadTree(filePath)
	if err != nil {
		return nil, coatRules{}, coatFileTree{}, 0, err
	}

	stmt, err := lookupRangeStatement(tree, filePath, rng, mustBeBlock)
	if err != nil {
		return nil, coatRules{}, coatFileTree{}, 0, err
	}

	return ws, rules, coatFileTree{ID: 0, Tree: tree}, stmt, nil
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

func addCoatLayer(
	file coatFileTree,
	site coatSite,
	rules coatRules,
	role string,
	after *coatSite,
	options []string,
) ([]jomini.Edit, error) {
	coatStmt, err := findCoatStmt(file, site)
	if err != nil {
		return nil, err
	}

	cur := file.Tree.Statements[coatStmt]
	coatKey := file.Tree.Unquoted(cur.Key)
	if !cur.IsBlock() {
		return nil, fmt.Errorf("%s is written as another coat's key", coatKey)
	}

	entries := childEntries(stmtEntry{file: file, stmt: coatStmt})
	if role == layerRolePattern {
		if _, ok := findLastEntry(entries, layerRolePattern); ok {
			return nil, fmt.Errorf("%s has a pattern already", coatKey)
		}
	}

	lines, err := makeLayerLines(rules, role, coatKey, options)
	if err != nil {
		return nil, err
	}

	body := strings.Join(lines, "\n")
	if after == nil {
		for _, entry := range entries {
			if _, ok := rules.Layers[entryKey(entry)]; ok {
				return singleCoatEdit(file.Tree.AddBefore(entry.stmt, body))
			}
		}

		return singleCoatEdit(file.Tree.Add(coatStmt, body))
	}

	afterStmt, err := findCoatStmt(file, *after)
	if err != nil || file.Tree.Statements[afterStmt].Parent != coatStmt {
		return nil, fmt.Errorf("a layer of %s can only follow another of its own", coatKey)
	}

	return singleCoatEdit(file.Tree.AddAfter(afterStmt, body))
}

func moveCoatLayer(file coatFileTree, layer, target coatSite) ([]jomini.Edit, error) {
	layerStmt, err := findCoatStmt(file, layer)
	if err != nil {
		return nil, err
	}

	targetStmt, err := findCoatStmt(file, target)
	if err != nil {
		return nil, err
	}

	edits, ok := file.Tree.Move(layerStmt, targetStmt)
	if !ok {
		return nil, errors.New("cannot move layer to target")
	}

	return edits, nil
}

func addCoatInstances(file coatFileTree, rules coatRules, layers []coatSite) ([]jomini.Edit, error) {
	if len(layers) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	edits := make([]jomini.Edit, 0, len(layers))
	for _, site := range layers {
		stmt, err := findCoatStmt(file, site)
		if err != nil {
			return nil, err
		}

		role := entryKey(stmtEntry{file: file, stmt: stmt})
		layerRule, ok := rules.Layers[role]
		if !ok || layerRule.NewInstance == "" {
			return nil, fmt.Errorf("a %s has no instances", role)
		}

		edit, ok := file.Tree.Add(stmt, layerRule.NewInstance)
		if !ok {
			return nil, fmt.Errorf("cannot add instance to %s", role)
		}

		edits = append(edits, edit)
	}

	return edits, nil
}

func setCoatProperties(
	file coatFileTree, rules coatRules, properties []coatPropertyEdit,
) ([]jomini.Edit, error) {
	if len(properties) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	var edits []jomini.Edit
	for _, property := range properties {
		blockStmt, err := findCoatStmt(file, property.Site)
		if err != nil {
			return nil, err
		}

		edit, hasEdit, ok := propertyEdit(file, blockStmt, rules, property)
		if !hasEdit {
			continue
		}

		if !ok {
			return nil, fmt.Errorf("cannot set %s", property.Key)
		}

		edits = append(edits, edit)
	}

	return edits, nil
}

func deleteCoatBlocks(file coatFileTree, sites []coatSite) ([]jomini.Edit, error) {
	if len(sites) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	stmts := make([]int32, len(sites))
	for i, site := range sites {
		stmt, err := findCoatStmt(file, site)
		if err != nil {
			return nil, err
		}

		stmts[i] = stmt
	}

	slices.SortFunc(stmts, func(first, second int32) int {
		a := file.Tree.Statements[first].Span
		b := file.Tree.Statements[second].Span

		return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(b.End, a.End))
	})

	var edits []jomini.Edit
	var covered jomini.Span
	for _, stmt := range stmts {
		span := file.Tree.Statements[stmt].Span
		if !covered.IsEmpty() && span.Start >= covered.Start && span.End <= covered.End {
			continue
		}

		edit, ok := file.Tree.Delete(stmt)
		if !ok {
			return nil, errors.New("cannot delete coat block")
		}

		covered = span
		edits = append(edits, edit)
	}

	return edits, nil
}

func pasteCoat(file coatFileTree, site coatSite, rules coatRules, script string) ([]jomini.Edit, error) {
	lines, err := parseCoatScript(rules, script)
	if err != nil {
		return nil, err
	}

	coatStmt, err := findCoatStmt(file, site)
	if err != nil {
		return nil, err
	}

	key := file.Tree.Unquoted(file.Tree.Statements[coatStmt].Key)
	nextText := strings.TrimRight(formatCoatBlock(key, lines), "\n")

	return singleCoatEdit(file.Tree.Replace(coatStmt, nextText))
}

func buildCoat(rules coatRules, label, script string, patterns []string) (key, text string, err error) {
	key = files.ToSlug(label)
	if key == "" {
		return "", "", errors.New("the coat's name needs a letter or a digit")
	}

	if strings.TrimSpace(script) != "" {
		lines, err := parseCoatScript(rules, script)
		if err != nil {
			return "", "", err
		}

		return key, formatCoatBlock(key, lines), nil
	}

	lines, err := makeLayerLines(rules, layerRolePattern, key, patterns)
	if err != nil {
		return "", "", err
	}

	lines = append(lines, rules.NewFields...)

	return key, formatCoatBlock(key, lines), nil
}

func coatText(file coatFileTree, site coatSite) (string, error) {
	coatStmt, err := findCoatStmt(file, site)
	if err != nil {
		return "", err
	}

	var builder strings.Builder
	for _, constStmt := range file.Tree.ConstantsUsed(coatStmt) {
		builder.WriteString(file.Tree.Text(file.Tree.Statements[constStmt].Span))
		builder.WriteByte('\n')
	}

	builder.WriteString(file.Tree.Text(file.Tree.Statements[coatStmt].Span))
	builder.WriteByte('\n')

	return builder.String(), nil
}

func propertyEdit(
	file coatFileTree,
	block int32,
	rules coatRules,
	property coatPropertyEdit,
) (edit jomini.Edit, hasEdit, ok bool) {
	entries := childEntries(stmtEntry{file: file, stmt: block})
	current, exists := findLastEntry(entries, property.Key)
	currentStmt := current.stmt
	if property.Color != nil && exists {
		if recolored, recoloredOK := file.Tree.Recolor(currentStmt, *property.Color); recoloredOK {
			return recolored, true, true
		}
	}

	value := propertyValue(property)
	switch {
	case value == "":
		if !exists {
			return jomini.Edit{}, false, true
		}

		del, delOK := file.Tree.Delete(currentStmt)

		return del, true, delOK

	case exists:
		cur := file.Tree.Statements[currentStmt]
		if strings.HasPrefix(file.Tree.Text(cur.Value), `"`) && !strings.HasPrefix(value, `"`) {
			rep, repOK := file.Tree.Replace(currentStmt, property.Key+" = "+value)

			return rep, true, repOK
		}

		set, setOK := file.Tree.SetValue(currentStmt, value)

		return set, true, setOK
	}

	after := int32(0)
	for _, entry := range entries {
		key := entryKey(entry)
		_, isLayer := rules.Layers[key]
		isBlock := file.Tree.Statements[entry.stmt].IsBlock()
		if (isLayer && !isBlock) || (!isLayer && key != coatInstanceKey) {
			after = entry.stmt
		}
	}

	line := property.Key + " = " + value
	if after > 0 {
		added, addOK := file.Tree.AddAfter(after, line)

		return added, true, addOK
	}

	added, addOK := file.Tree.Add(block, line)

	return added, true, addOK
}

func propertyValue(property coatPropertyEdit) string {
	switch {
	case property.Raw != "":
		return property.Raw

	case property.Text != "":
		return `"` + property.Text + `"`

	case property.Color != nil:
		return jomini.FormatColorRGB(*property.Color)

	case property.Number != nil:
		return numberText(*property.Number)

	case len(property.Numbers) > 0:
		numbers := make([]string, len(property.Numbers))
		for i, number := range property.Numbers {
			numbers[i] = numberText(number)
		}

		return "{ " + strings.Join(numbers, " ") + " }"
	}

	return ""
}

func numberText(number float64) string {
	return strconv.FormatFloat(math.Round(number*1e6)/1e6, 'f', -1, 64)
}

func makeLayerLines(
	rules coatRules, role, coatKey string, options []string,
) ([]string, error) {
	layer, ok := rules.Layers[role]
	if !ok {
		return nil, fmt.Errorf("a coat of arms has no layer %s", role)
	}

	var pool []string
	for _, option := range options {
		if role == layerRoleSub && option == coatKey {
			continue
		}

		pool = append(pool, option)
	}

	if len(pool) == 0 {
		return nil, fmt.Errorf("the game has nothing to make a %s of", role)
	}

	position := slices.IndexFunc(pool, func(option string) bool {
		return strings.HasPrefix(option, layer.NewTexture)
	})
	picked := pool[max(position, 0)]

	lines := make([]string, 0, len(layer.NewFields))
	for _, field := range layer.NewFields {
		lines = append(lines, strings.ReplaceAll(field, "%s", picked))
	}

	if layer.NewInstance == "" {
		return lines, nil
	}

	block := make([]string, 0, len(lines)+3)
	block = append(block, role+" = {")
	for _, line := range lines {
		block = append(block, "\t"+line)
	}

	for line := range strings.Lines(layer.NewInstance) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			block = append(block, "\t"+line)
		}
	}

	return append(block, "}"), nil
}

func parseCoatScript(rules coatRules, script string) ([]string, error) {
	tree := jomini.Parse(script)
	if len(tree.Diagnostics) > 0 {
		line := tree.Lines.ToPosition(tree.Diagnostics[0].Span.Start).Line + 1

		return nil, fmt.Errorf("the script has an error in line %d", line)
	}

	isCoatField := func(entry stmtEntry) bool {
		key := entryKey(entry)
		_, isLayer := rules.Layers[key]

		return isLayer || key == coatParentKey || slices.Contains(rules.ColorKeys, key)
	}

	inner := script
	top := childEntries(stmtEntry{file: coatFileTree{Tree: tree}})
	if len(top) == 1 && tree.Statements[top[0].stmt].IsBlock() && !isCoatField(top[0]) {
		block := tree.Statements[top[0].stmt].Block
		inner = script[block.Start+1 : block.End-1]
		top = childEntries(top[0])
	}

	if !slices.ContainsFunc(top, isCoatField) {
		return nil, errors.New("the script is no coat of arms")
	}

	var lines []string
	for line := range strings.Lines(inner) {
		if clean := strings.TrimSpace(line); clean != "" {
			lines = append(lines, clean)
		}
	}

	return lines, nil
}

func formatCoatBlock(key string, lines []string) string {
	var builder strings.Builder
	builder.WriteString(key)
	builder.WriteString(" = {\n")
	depth := 1
	for _, rawLine := range lines {
		for part := range strings.Lines(rawLine) {
			clean := strings.TrimSpace(part)
			if clean == "" {
				continue
			}

			leadingClose, net := braceBalance(clean)
			builder.WriteString(strings.Repeat("\t", max(depth-leadingClose, 1)))
			builder.WriteString(clean)
			builder.WriteByte('\n')
			depth = max(depth+net, 1)
		}
	}

	builder.WriteString("}\n")

	return builder.String()
}

func braceBalance(line string) (leadingClose, net int) {
	inQuote := false
	leading := true
	for i := 0; i < len(line); i++ {
		char := line[i]
		if inQuote {
			if char == '\\' && i+1 < len(line) {
				i++

				continue
			}

			if char == '"' {
				inQuote = false
			}

			continue
		}

		switch char {
		case '"':
			inQuote = true
			leading = false

		case '#':
			return leadingClose, net

		case '{':
			net++
			leading = false

		case '}':
			net--
			if leading {
				leadingClose++
			}

		case ' ', '\t':

		default:
			leading = false
		}
	}

	return leadingClose, net
}

func findCoatStmt(file coatFileTree, site coatSite) (int32, error) {
	if file.Tree == nil || site.File != file.ID {
		return 0, fmt.Errorf("site in file %d does not match file %d", site.File, file.ID)
	}

	for stmt := file.Tree.FindStatement(site.Span.Start); stmt > 0; stmt = file.Tree.Statements[stmt].Parent {
		if file.Tree.Statements[stmt].Span == site.Span {
			return stmt, nil
		}
	}

	line := file.Tree.Lines.ToPosition(site.Span.Start).Line + 1

	return 0, fmt.Errorf("file %d has changed at line %d", file.ID, line)
}

func singleCoatEdit(edit jomini.Edit, ok bool) ([]jomini.Edit, error) {
	if !ok {
		return nil, errors.New("cannot edit coat statement")
	}

	return []jomini.Edit{edit}, nil
}
