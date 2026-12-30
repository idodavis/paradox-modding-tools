package workspace

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/texture"
)

// FindPicture returns the image path shown for definition and whether it is drawn as a silhouette.
func (w *Workspace) FindPicture(definition index.Site) (string, bool) {
	if w.Index.ToReference(definition).Database == w.Schema.Events {
		return w.findEventPicture(definition), false
	}

	seen := map[index.Site]bool{}
	for !seen[definition] {
		seen[definition] = true
		if file, silhouette := w.findRowPicture(definition, lang.PictureIcon); file != "" {
			return file, silhouette
		}

		definition = w.findPictureSource(definition)
	}

	return "", false
}

func (w *Workspace) findPictureSource(definition index.Site) index.Site {
	for _, relation := range w.Index.ListRelations(w.Schema, definition, index.RelationLevel) {
		if relation.Target == definition {
			return relation.Source
		}
	}

	for _, name := range w.listNames(w.Index.ListPictures(definition, lang.PictureIcon), lang.FilesDatabase) {
		for _, database := range w.Index.ListDatabases(name) {
			winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: database, Name: name})
			if ok {
				return winner.Site
			}
		}
	}

	return definition
}

// FindPainting returns the background painting image path behind definition, or "".
func (w *Workspace) FindPainting(definition index.Site) string {
	file, _ := w.findRowPicture(definition, lang.PicturePainting)

	return file
}

func (w *Workspace) findRowPicture(
	definition index.Site, pictureKind lang.PictureKind,
) (string, bool) {
	reference := w.Index.ToReference(definition)
	tryRows := func(rows []facts.Picture, silhouette bool) (string, bool) {
		for _, pic := range rows {
			for _, rowPath := range w.listPicturePaths(definition, pic, pictureKind) {
				if file, ok := w.Index.FindIcon(w.Schema, reference.Database, rowPath); ok {
					return file, silhouette
				}
			}
		}

		return "", false
	}

	if db := w.Schema.Databases[reference.Database]; db != nil {
		if pictureKind == lang.PicturePainting {
			return tryRows(db.Facts.Painting, false)
		}

		if file, sil := tryRows(db.Facts.Picture, false); file != "" {
			return file, sil
		}

		if file, sil := tryRows(db.Facts.Silhouette, true); file != "" {
			return file, sil
		}
	}

	if pictureKind == lang.PictureIcon {
		return tryRows(w.Schema.DefaultPictures, false)
	}

	return "", false
}

func (w *Workspace) listPicturePaths(
	definition index.Site, pic facts.Picture, pictureKind lang.PictureKind,
) []string {
	if pic.Key != "" {
		names := w.listNames(w.Index.ListPictures(definition, pictureKind), lang.FilesDatabase)
		if pic.Folder == "" {
			return names
		}

		prefixed := make([]string, 0, len(names)*2)
		for _, name := range names {
			prefixed = append(prefixed, name, pic.Folder+"/"+strings.TrimPrefix(name, "/"))
		}

		return prefixed
	}

	if pic.Field == "" {
		if pic.Pattern == "" {
			return nil
		}

		return []string{strings.ReplaceAll(pic.Pattern, "*", w.Index.ToReference(definition).Name)}
	}

	tree, statement, err := w.FindStatement(definition)
	if err != nil {
		return nil
	}

	var paths []string
	for _, value := range listValues(tree, statement, pic.Field) {
		paths = append(paths, strings.ReplaceAll(pic.Pattern, "*", value))
	}

	return paths
}

func (w *Workspace) listNames(sites []index.Site, database string) []string {
	var names []string
	for _, site := range sites {
		if reference := w.Index.ToReference(site); reference.Database == database {
			names = append(names, reference.Name)
		}
	}

	return names
}

func (w *Workspace) findEventPicture(event index.Site) string {
	marks := w.Index.ListPictures(event, lang.PictureIcon)
	for _, path := range w.listNames(marks, lang.FilesDatabase) {
		if file, ok := w.Index.ResolveTexture(path); ok && texture.IsImage(file) {
			return file
		}
	}

	for _, chain := range w.Game.EventPainting.Chains {
		if len(chain.Steps) == 0 {
			continue
		}

		step := chain.Steps[0]
		names := w.listNames(marks, cmp.Or(step.Names, step.Database))
		if target, ok := w.findStepTarget(step, names); ok {
			if file := w.followPaintingChain(chain, target); file != "" {
				return file
			}
		}
	}

	return ""
}

func (w *Workspace) followPaintingChain(chain game.PaintingChain, target index.Site) string {
	tree, statement, err := w.FindStatement(target)
	if err != nil {
		return ""
	}

	database := chain.Steps[0].Database
	for _, step := range chain.Steps[1:] {
		next, ok := w.findStepTarget(step, listValues(tree, statement, step.Key))
		if !ok {
			return ""
		}

		if tree, statement, err = w.FindStatement(next); err != nil {
			return ""
		}

		database = step.Database
	}

	fileKey := cmp.Or(chain.FileKey, w.Game.EventPainting.FileKey)
	for range maxValueDepth {
		file := w.resolveImage(tree, statement, fileKey)
		names := listValues(tree, statement, chain.Fallback)
		if file != "" || chain.Fallback == "" || len(names) == 0 {
			return file
		}

		winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: database, Name: names[0]})
		if !ok {
			return ""
		}

		if tree, statement, err = w.FindStatement(winner.Site); err != nil {
			return ""
		}
	}

	return ""
}

func (w *Workspace) findStepTarget(step game.PaintingStep, values []string) (index.Site, bool) {
	if len(values) == 0 {
		return index.Site{}, false
	}

	if step.Names == "" {
		winner, ok := w.Index.FindKept(w.Schema, lang.Reference{Database: step.Database, Name: values[0]})

		return winner.Site, ok
	}

	for _, site := range w.Index.ListDefinitions(step.Database) {
		written := w.listNames(w.Index.ListReferences(site), step.Names)
		lacksAny := slices.ContainsFunc(values, func(value string) bool {
			return !slices.Contains(written, value)
		})
		if lacksAny {
			continue
		}

		if winner, ok := w.Index.FindKept(w.Schema, w.Index.ToReference(site)); ok && winner.Site == site {
			return site, true
		}
	}

	return index.Site{}, false
}

func (w *Workspace) resolveImage(tree *jomini.Tree, statement int32, keyPath string) string {
	values := listValues(tree, statement, keyPath)
	if len(values) == 0 {
		return ""
	}

	file, ok := w.Index.ResolveTexture(values[0])
	if !ok || !texture.IsImage(file) {
		return ""
	}

	return file
}

func listValues(tree *jomini.Tree, statement int32, keyPath string) []string {
	if keyPath == "" {
		return nil
	}

	keys := strings.Split(keyPath, "/")
	for _, key := range keys[:len(keys)-1] {
		block, ok := pickBlock(tree, statement, key)
		if !ok {
			return nil
		}

		statement = block
	}

	var values []string
	lastKey := keys[len(keys)-1]
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		switch {
		case tree.Text(current.Key) != lastKey:

		case !current.IsBlock():
			values = append(values, tree.Unquoted(current.Value))

		default:
			for item := range tree.Children(child) {
				if !tree.Statements[item].IsBlock() {
					values = append(values, tree.Unquoted(tree.Statements[item].Value))
				}
			}
		}
	}

	return values
}

func pickBlock(tree *jomini.Tree, statement int32, key string) (int32, bool) {
	name, filter, isFiltered := strings.Cut(strings.TrimSuffix(key, "]"), "[")
	field, wanted, _ := strings.Cut(filter, "=")

	first := int32(0)
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		if tree.Text(current.Key) != name || !current.IsBlock() {
			continue
		}

		written, _ := tree.FindChildValue(child, field)
		_, isConditional := tree.FindChild(child, lang.TriggerKey)
		switch {
		case isFiltered && written == wanted, !isFiltered && !isConditional:
			return child, true

		case !isFiltered && first == 0:
			first = child
		}
	}

	return first, first != 0
}
