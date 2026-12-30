package coat

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// Property is one value to write on a coat, layer, or instance block. Leaving every value field
// empty deletes the key from the block.
type Property struct {
	Site    Site         `json:"site"`
	Key     string       `json:"key"`
	Text    string       `json:"text"`
	Raw     string       `json:"raw"`
	Color   *jomini.RGBA `json:"color"`
	Number  *float64     `json:"number"`
	Numbers []float64    `json:"numbers"`
}

// AddLayer returns the edit that writes a new layer in a coat after another of its own layers, or
// before them all when after is nil. It returns an error if the coat is an alias, already has a
// pattern, has no candidate options, or after is not a direct child of the coat.
func AddLayer(
	file FileTree,
	site Site,
	rules Rules,
	role LayerRole,
	after *Site,
	options []string,
) ([]jomini.Edit, error) {
	coatStmt, err := findStmt(file, site)
	if err != nil {
		return nil, err
	}

	cur := file.Tree.Statements[coatStmt]
	coatKey := file.Tree.Unquoted(cur.Key)
	if !cur.IsBlock() {
		return nil, fmt.Errorf("%s is written as another coat's key", coatKey)
	}

	if role == RolePattern {
		if _, ok := file.Tree.FindChild(coatStmt, string(RolePattern)); ok {
			return nil, fmt.Errorf("%s has a pattern already", coatKey)
		}
	}

	lines, err := makeLayerLines(rules, role, coatKey, options)
	if err != nil {
		return nil, err
	}

	body := strings.Join(lines, "\n")
	if after == nil {
		for child := range file.Tree.Children(coatStmt) {
			if _, ok := rules.Layers[LayerRole(file.Tree.Unquoted(file.Tree.Statements[child].Key))]; ok {
				return singleEdit(file.Tree.AddBefore(child, body))
			}
		}

		return singleEdit(file.Tree.Add(coatStmt, body))
	}

	afterStmt, err := findStmt(file, *after)
	if err != nil || file.Tree.Statements[afterStmt].Parent != coatStmt {
		return nil, fmt.Errorf("a layer of %s can only follow another of its own", coatKey)
	}

	return singleEdit(file.Tree.AddAfter(afterStmt, body))
}

// MoveLayer returns the edits that move a layer to the position of a sibling layer in the same
// coat.
func MoveLayer(file FileTree, layer, target Site) ([]jomini.Edit, error) {
	layerStmt, err := findStmt(file, layer)
	if err != nil {
		return nil, err
	}

	targetStmt, err := findStmt(file, target)
	if err != nil {
		return nil, err
	}

	edits, ok := file.Tree.Move(layerStmt, targetStmt)
	if !ok {
		return nil, errors.New("cannot move layer to target")
	}

	return edits, nil
}

// AddInstances returns the edits that add a new instance block to each layer site.
func AddInstances(file FileTree, rules Rules, layers []Site) ([]jomini.Edit, error) {
	if len(layers) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	edits := make([]jomini.Edit, 0, len(layers))
	for _, site := range layers {
		stmt, err := findStmt(file, site)
		if err != nil {
			return nil, err
		}

		role := LayerRole(file.Tree.Unquoted(file.Tree.Statements[stmt].Key))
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

// SetProperties returns the edits that write or delete properties on blocks in one file. Existing
// color blocks keep their color-space syntax when recolored.
func SetProperties(file FileTree, rules Rules, properties []Property) ([]jomini.Edit, error) {
	if len(properties) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	var edits []jomini.Edit
	for _, property := range properties {
		blockStmt, err := findStmt(file, property.Site)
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

// DeleteBlocks returns the edits that remove coats, layers, or instances from one file. Nested
// sites covered by an outer deleted block are skipped.
func DeleteBlocks(file FileTree, sites []Site) ([]jomini.Edit, error) {
	if len(sites) == 0 {
		return nil, errors.New("there is nothing to change")
	}

	stmts := make([]int32, len(sites))
	for i, site := range sites {
		stmt, err := findStmt(file, site)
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

// Paste returns the edit that replaces a coat block with validated coat script, preserving the
// coat's existing key.
func Paste(file FileTree, site Site, rules Rules, script string) ([]jomini.Edit, error) {
	lines, err := ParseScript(rules, script)
	if err != nil {
		return nil, err
	}

	coatStmt, err := findStmt(file, site)
	if err != nil {
		return nil, err
	}

	key := file.Tree.Unquoted(file.Tree.Statements[coatStmt].Key)
	nextText := strings.TrimRight(FormatBlock(key, lines), "\n")

	return singleEdit(file.Tree.Replace(coatStmt, nextText))
}

// Build validates and writes a new coat block from a display label and optional coat script,
// returning its slug key and script text. When script is empty, Build creates a starter coat using
// rules and patterns.
func Build(rules Rules, label, script string, patterns []string) (key, text string, err error) {
	key = files.ToSlug(label)
	if key == "" {
		return "", "", errors.New("the coat's name needs a letter or a digit")
	}

	if strings.TrimSpace(script) != "" {
		lines, err := ParseScript(rules, script)
		if err != nil {
			return "", "", err
		}

		return key, FormatBlock(key, lines), nil
	}

	lines, err := makeLayerLines(rules, RolePattern, key, patterns)
	if err != nil {
		return "", "", err
	}

	lines = append(lines, rules.NewFields...)

	return key, FormatBlock(key, lines), nil
}

// Text returns the script text of a coat statement preceded by every @constant it references.
func Text(file FileTree, site Site) (string, error) {
	coatStmt, err := findStmt(file, site)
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
	file FileTree,
	block int32,
	rules Rules,
	property Property,
) (edit jomini.Edit, hasEdit, ok bool) {
	currentStmt, exists := file.Tree.FindChild(block, property.Key)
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
	for child := range file.Tree.Children(block) {
		cur := file.Tree.Statements[child]
		key := file.Tree.Unquoted(cur.Key)
		_, isLayer := rules.Layers[LayerRole(key)]
		if (isLayer && !cur.IsBlock()) || (!isLayer && key != coatInstance) {
			after = child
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

func propertyValue(property Property) string {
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
	rules Rules,
	role LayerRole,
	coatKey string,
	options []string,
) ([]string, error) {
	layer, ok := rules.Layers[role]
	if !ok {
		return nil, fmt.Errorf("a coat of arms has no layer %s", role)
	}

	var pool []string
	for _, option := range options {
		if role == RoleSub && option == coatKey {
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
	block = append(block, string(role)+" = {")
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

// ParseScript validates coat script, strips an optional outer coat wrapper, and returns trimmed
// non-empty inner lines.
func ParseScript(rules Rules, script string) ([]string, error) {
	tree := jomini.Parse(script)
	if len(tree.Diagnostics) > 0 {
		line := tree.Lines.ToPosition(tree.Diagnostics[0].Span.Start).Line + 1

		return nil, fmt.Errorf("the script has an error in line %d", line)
	}

	isLayer := func(stmt int32) bool {
		_, ok := rules.Layers[LayerRole(tree.Unquoted(tree.Statements[stmt].Key))]

		return ok
	}

	inner := script
	top := slices.Collect(tree.Children(0))
	if len(top) == 1 && tree.Statements[top[0]].IsBlock() && !isLayer(top[0]) {
		block := tree.Statements[top[0]].Block
		inner = script[block.Start+1 : block.End-1]
		top = slices.Collect(tree.Children(top[0]))
	}

	if !slices.ContainsFunc(top, isLayer) {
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

// FormatBlock writes a top-level coat block with key and indented lines.
func FormatBlock(key string, lines []string) string {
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

func findStmt(file FileTree, site Site) (int32, error) {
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

func singleEdit(edit jomini.Edit, ok bool) ([]jomini.Edit, error) {
	if !ok {
		return nil, errors.New("cannot edit coat statement")
	}

	return []jomini.Edit{edit}, nil
}
