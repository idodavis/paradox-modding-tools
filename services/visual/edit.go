package visual

import (
	"errors"
	"fmt"
	"math"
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

// AddLayer returns the edit that writes a new layer of a role in a coat, after another of its own
// layers, or before them all where that is nil. A coat written as another's key has no place for
// one, and a coat with a pattern has none for another.
func (s *Service) AddLayer(coat document.Site, role LayerRole, after *document.Site) (loadorder.FileEdit, error) {
	e, err := s.openFile(coat.Path)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	block, err := e.findStatement(coat)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	coatKey := e.tree.Unquoted(e.tree.Statements[block].Key)
	if !e.tree.Statements[block].IsBlock() {
		return loadorder.FileEdit{}, fmt.Errorf("%s is written as another coat's key", coatKey)
	}
	if _, ok := e.tree.FindChild(block, string(RolePattern)); ok && role == RolePattern {
		return loadorder.FileEdit{}, fmt.Errorf("%s has a pattern already", coatKey)
	}

	lines, err := makeLayerLines(e.loadOrder, e.facts, role, coatKey)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	if after == nil {
		return e.makeEdit("Add a layer", e.addFirstLayer(block, lines))
	}

	above, err := e.findStatement(*after)
	if err != nil {
		return loadorder.FileEdit{}, err
	}
	if e.tree.Statements[above].Parent != block {
		return loadorder.FileEdit{}, fmt.Errorf("a layer of %s can only follow another of its own", coatKey)
	}

	return e.makeEdit("Add a layer", jomini.EditRequest{Act: jomini.AddAfter, Statement: above, Lines: lines})
}

// MoveLayer returns the edit that moves a layer to the place of another of the same coat.
func (s *Service) MoveLayer(layer, target document.Site) (loadorder.FileEdit, error) {
	e, err := s.openFile(layer.Path)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	statements, err := e.findStatements([]document.Site{layer, target})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return e.makeEdit("Move a layer",
		jomini.EditRequest{Act: jomini.Move, Statement: statements[0], Target: statements[1]})
}

// AddInstances returns the edit that writes a new instance in each of the given layers of a file.
func (s *Service) AddInstances(layers []document.Site) (loadorder.FileEdit, error) {
	e, statements, err := s.openSites(layers)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	var requests []jomini.EditRequest
	for _, statement := range statements {
		layer, ok := lookupLayer(e.tree, statement, e.facts)
		if !ok || layer.NewInstance == "" {
			return loadorder.FileEdit{}, fmt.Errorf("a %s has no instances", e.tree.Unquoted(e.tree.Statements[statement].Key))
		}

		requests = append(requests, jomini.EditRequest{
			Act: jomini.AddLast, Statement: statement, Lines: []string{layer.NewInstance},
		})
	}

	return e.makeEdit("Add an instance", requests...)
}

// A Property is what one property of a block is to be: a text, a color, a number or several
// numbers. One with none of them is taken out of the block.
type Property struct {
	// Site is the block: a coat's, a layer's or an instance's.
	Site document.Site `json:"site"`
	Key  string        `json:"key"`

	Text    string        `json:"text"`
	Color   *jomini.Color `json:"color"`
	Number  *float64      `json:"number"`
	Numbers []float64     `json:"numbers"`
}

// SetProperties returns the edit that writes properties of any blocks of one file. A color keeps
// the form it was written in, and a property the block did not have goes after its others.
func (s *Service) SetProperties(properties []Property) (loadorder.FileEdit, error) {
	var sites []document.Site
	for _, property := range properties {
		sites = append(sites, property.Site)
	}

	e, blocks, err := s.openSites(sites)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	var requests []jomini.EditRequest
	for position, property := range properties {
		if request, ok := e.setProperty(blocks[position], property); ok {
			requests = append(requests, request)
		}
	}

	return e.makeEdit("Change a coat of arms", requests...)
}

// RemoveBlocks returns the edit that takes coats, layers or instances out of a file.
func (s *Service) RemoveBlocks(sites []document.Site) (loadorder.FileEdit, error) {
	e, statements, err := s.openSites(sites)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	slices.Sort(statements)

	var requests []jomini.EditRequest
	for _, statement := range slices.Compact(statements) {
		// One inside another goes with it.
		holder := e.tree.Statements[statement].Parent
		for holder > 0 && !slices.Contains(statements, holder) {
			holder = e.tree.Statements[holder].Parent
		}

		if holder == 0 {
			requests = append(requests, jomini.EditRequest{Act: jomini.Remove, Statement: statement})
		}
	}

	return e.makeEdit("Delete from a coat of arms", requests...)
}

// PasteCoat returns the edit that puts a script in place of all a coat holds. The script is as the
// game's coat designer copies it, or a coat with its key and braces. One that is no coat of arms is
// an error.
func (s *Service) PasteCoat(coat document.Site, script string) (loadorder.FileEdit, error) {
	e, statements, err := s.openSites([]document.Site{coat})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	lines, err := readCoatLines(script, e.facts)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	written := e.tree.Statements[statements[0]]
	head := e.tree.Text[written.Span.Start:written.ResolveValueSpan().Start]

	return e.makeEdit("Paste a coat of arms",
		jomini.EditRequest{
			Act: jomini.AddBefore, Statement: statements[0], Lines: slices.Concat([]string{head + "{"}, lines, []string{"}"}),
		},
		jomini.EditRequest{Act: jomini.Remove, Statement: statements[0]})
}

// CreateCoat returns the edit that makes a file of a mod with a coat of a name: the one a script
// writes, as PasteCoat takes it, or a plain one where that is "".
func (s *Service) CreateCoat(modID, name, script string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	facts, key := &lookupFacts(open.Game).Coats, files.ToSlug(name)
	lines, err := makeLayerLines(open.LoadOrder, facts, RolePattern, key)
	lines = append(lines, facts.NewFields...)
	if strings.TrimSpace(script) != "" {
		lines, err = readCoatLines(script, facts)
	}
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	// An empty file's tree indents the lines as a new file has them.
	edits, err := jomini.Parse("").Edit(jomini.EditRequest{
		Act: jomini.AddLast, Lines: slices.Concat([]string{key + " = {"}, lines, []string{"}"}),
	})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	text, err := edits.Apply("")
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return makeCoatFile(open.LoadOrder, modID, key, text)
}

// CopyCoat returns the edit that makes a file of a mod with a coat as it is written, under its own
// key, and the constants it uses.
func (s *Service) CopyCoat(coat document.Site, modID string) (loadorder.FileEdit, error) {
	e, statements, err := s.openSites([]document.Site{coat})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	written := e.tree.Statements[statements[0]]
	text := e.tree.TextAt(written.Span) + "\n"

	// A constant is declared above what uses it, which may be another constant.
	for _, statement := range slices.Backward(slices.Collect(e.tree.Children(0))) {
		declared := e.tree.Statements[statement]
		name, isConstant := strings.CutPrefix(e.tree.TextAt(declared.Key), "@")
		if isConstant && declared.Span.End <= written.Span.Start && strings.Contains(text, name) {
			text = e.tree.TextAt(declared.Span) + "\n" + text
		}
	}

	return makeCoatFile(e.loadOrder, modID, files.ToSlug(e.tree.Unquoted(written.Key)), text)
}

// A coatFile is a file of coats that an edit is made for, as it is typed.
type coatFile struct {
	path      string
	tree      *jomini.Tree
	loadOrder *loadorder.LoadOrder
	facts     *coatFacts
}

func (s *Service) openFile(filePath string) (*coatFile, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	tree := open.LoadOrder.FindDocument(filePath).Tree
	if tree == nil {
		return nil, fmt.Errorf("%s has no coat of arms", filepath.Base(filePath))
	}

	return &coatFile{
		path: filePath, tree: tree, loadOrder: open.LoadOrder, facts: &lookupFacts(open.Game).Coats,
	}, nil
}

// openSites returns the file that sites are in, with the statement at each.
func (s *Service) openSites(sites []document.Site) (*coatFile, []int32, error) {
	if len(sites) == 0 {
		return nil, nil, errors.New("there is nothing to change")
	}

	e, err := s.openFile(sites[0].Path)
	if err != nil {
		return nil, nil, err
	}

	statements, err := e.findStatements(sites)

	return e, statements, err
}

func (e *coatFile) findStatements(sites []document.Site) ([]int32, error) {
	var statements []int32
	for _, site := range sites {
		statement, err := e.findStatement(site)
		if err != nil {
			return nil, err
		}

		statements = append(statements, statement)
	}

	return statements, nil
}

// findStatement returns the statement at a site, and an error where the file has changed since the
// site was given, or is another.
func (e *coatFile) findStatement(site document.Site) (int32, error) {
	statement, ok := e.tree.LookupStatementAt(site.Range)
	if !ok || site.Path != e.path {
		return 0, fmt.Errorf("%s has changed at line %d", filepath.Base(site.Path), site.Range.StartLine)
	}

	return statement, nil
}

// makeEdit returns the edit of the file that the requests make.
func (e *coatFile) makeEdit(label string, requests ...jomini.EditRequest) (loadorder.FileEdit, error) {
	edits, err := e.tree.Edit(requests...)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return loadorder.FileEdit{
		Label: label, Parts: []loadorder.EditPart{{Work: loadorder.WorkEdit, Path: e.path, Edits: edits}},
	}, nil
}

// addFirstLayer returns the request that writes lines above the first layer a coat's block has.
func (e *coatFile) addFirstLayer(block int32, lines []string) jomini.EditRequest {
	for child := range e.tree.Children(block) {
		if _, ok := lookupLayer(e.tree, child, e.facts); ok {
			return jomini.EditRequest{Act: jomini.AddBefore, Statement: child, Lines: lines}
		}
	}

	return jomini.EditRequest{Act: jomini.AddLast, Statement: block, Lines: lines}
}

// setProperty returns the request that writes a property in a block, and false where one that is
// to be taken out is not there.
func (e *coatFile) setProperty(block int32, property Property) (jomini.EditRequest, bool) {
	written, isWritten := e.tree.FindChild(block, property.Key)
	value := e.writeValue(written, property)
	switch {
	case value == "":
		return jomini.EditRequest{Act: jomini.Remove, Statement: written}, isWritten
	case isWritten:
		return jomini.EditRequest{Act: jomini.ReplaceValue, Statement: written, Value: value}, true
	}

	request := jomini.EditRequest{
		Act: jomini.AddLast, Statement: block, Lines: []string{property.Key + " = " + value},
	}
	for child := range e.tree.Children(block) {
		_, isLayer := lookupLayer(e.tree, child, e.facts)
		isPattern := isLayer && !e.tree.Statements[child].IsBlock()
		if isPattern || !isLayer && e.tree.Unquoted(e.tree.Statements[child].Key) != instanceKey {
			request.Act, request.Statement = jomini.AddAfter, child
		}
	}

	return request, true
}

// writeValue returns the value of a property as script writes it, and "" for none. written is the
// statement that has the value now, or 0.
func (e *coatFile) writeValue(written int32, property Property) string {
	switch {
	case property.Text != "":
		return `"` + property.Text + `"`

	case property.Color != nil:
		block, _ := e.tree.ToColorBlock(written)
		recolored, ok := block.Recolor(*property.Color)
		if !ok {
			// A color that was a name, or none, is written as rgb out of 255.
			block = jomini.ColorBlock{Tag: jomini.ColorTagRGB, Parts: []string{"255", "255", "255"}}
			recolored, _ = block.Recolor(*property.Color)
		}

		return recolored.ToText()

	case property.Number != nil:
		return writeNumber(*property.Number)

	case len(property.Numbers) > 0:
		var numbers []string
		for _, number := range property.Numbers {
			numbers = append(numbers, writeNumber(number))
		}

		return "{ " + strings.Join(numbers, " ") + " }"
	}

	return ""
}

// writeNumber returns a number as script writes it, with no more than six decimals.
func writeNumber(number float64) string {
	return strconv.FormatFloat(math.Round(number*1e6)/1e6, 'f', -1, 64)
}

// lookupLayer returns the facts of the layer a statement writes, and false where it writes none.
func lookupLayer(tree *jomini.Tree, statement int32, facts *coatFacts) (*layerFacts, bool) {
	layer, ok := facts.Layers[LayerRole(tree.Unquoted(tree.Statements[statement].Key))]

	return layer, ok
}

// makeLayerLines returns the lines of a new layer of a role, for the coat of a key.
func makeLayerLines(
	loadOrder *loadorder.LoadOrder, facts *coatFacts, role LayerRole, coatKey string,
) ([]string, error) {
	layer, ok := facts.Layers[role]
	if !ok {
		return nil, fmt.Errorf("a coat of arms has no layer %s", role)
	}

	// A sub lays on the first other coat, and any other layer has a texture.
	var names []string
	if role == RoleSub {
		names = slices.DeleteFunc(loadOrder.ListKeys(loadorder.CoatDatabase, ""), func(key string) bool { return key == coatKey })
	} else {
		for _, texture := range listTextures(loadOrder, layer.TextureFolder) {
			names = append(names, texture.Label)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("the game has nothing to make a %s of", role)
	}

	isNew := func(name string) bool { return strings.HasPrefix(name, layer.NewTexture) }
	name := names[max(slices.IndexFunc(names, isNew), 0)]

	var lines []string
	for _, field := range layer.NewFields {
		lines = append(lines, strings.ReplaceAll(field, "%s", name))
	}
	if layer.NewInstance == "" {
		return lines, nil
	}

	return slices.Concat([]string{string(role) + " = {"}, lines, []string{layer.NewInstance, "}"}), nil
}

// readCoatLines returns the lines of what a coat holds in a script, which may have the coat's key
// and braces around it.
func readCoatLines(script string, facts *coatFacts) ([]string, error) {
	tree := jomini.Parse(script)
	if len(tree.Errors) > 0 {
		return nil, fmt.Errorf("the script has an error in line %d", tree.Lines.ToTextPosition(tree.Errors[0].Span.Start).Line+1)
	}

	held, block := jomini.Span{End: len(script)}, int32(0)
	isLayer := func(statement int32) bool {
		_, ok := lookupLayer(tree, statement, facts)

		return ok
	}

	statements := slices.Collect(tree.Children(0))
	if len(statements) == 1 && tree.Statements[statements[0]].IsBlock() && !isLayer(statements[0]) {
		written := tree.Statements[statements[0]].Block
		held, block = jomini.Span{Start: written.Start + 1, End: written.End - 1}, statements[0]
	}

	if !slices.ContainsFunc(slices.Collect(tree.Children(block)), isLayer) {
		return nil, errors.New("the script is no coat of arms")
	}

	var lines []string
	for line := range strings.Lines(tree.TextAt(held)) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}

	return lines, nil
}

// makeCoatFile returns the edit that makes a file of a mod for one coat, named for its key, in the
// folder where the game has its own coats.
func makeCoatFile(loadOrder *loadorder.LoadOrder, modID, name, text string) (loadorder.FileEdit, error) {
	if name == "" {
		return loadorder.FileEdit{}, errors.New("the coat's name needs a letter or a digit")
	}

	isMod := func(root files.Root) bool { return root.Origin == modID }
	mod := slices.IndexFunc(loadOrder.Mounts.Roots, isMod)
	if mod < 0 {
		return loadorder.FileEdit{}, fmt.Errorf("the open workspace has no mod %q", modID)
	}

	folder := loadOrder.Schema.Databases[loadorder.CoatDatabase].Folder
	isVanilla := func(file files.File) bool { return file.Origin == files.OriginVanilla }
	coats := loadOrder.Mounts.ListLoaded(folder+"/", files.FormatScript)
	vanilla := slices.IndexFunc(coats, isVanilla)
	if vanilla < 0 {
		return loadorder.FileEdit{}, errors.New("the game has no coats of arms")
	}

	relativePath := path.Join(path.Dir(coats[vanilla].RelativePath), name+".txt")
	written := files.NewText(relativePath, text)

	return loadorder.FileEdit{Label: "Add " + path.Base(relativePath), Parts: []loadorder.EditPart{{
		Work: loadorder.WorkCreate, Path: files.Join(loadOrder.Mounts.Roots[mod].Folder, relativePath), Text: &written,
	}}}, nil
}
