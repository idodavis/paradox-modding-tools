package loadorder

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/internal/schema"
)

// A Fix is an edit offered for a finding, or for a definition to override.
type Fix struct {
	FileEdit

	// IsGuess is whether it may not be what was meant, as the nearest key may not.
	IsGuess bool `json:"isGuess"`

	// Caret is where the caret goes once the fix is applied: between the quotes of the first text
	// it adds, at the copy an override writes, and else after what it writes.
	Caret document.Site `json:"caret"`
}

// FindFix returns the fix of a finding, for the texts as they are now. A finding at several sites
// is fixed at each, and one of a localization key with every other key of its file that has no
// text. It returns false for a finding that is gone by now, for one in a file of the game or of an
// external mod, and where PMT has no fix.
func (l *LoadOrder) FindFix(finding document.Finding) (Fix, bool) {
	check := l.Schema.Checks[finding.Check]
	if check.Fix == nil || len(finding.Sites) == 0 {
		return Fix{}, false
	}

	var editPart EditPart
	var facts []string
	filePath := finding.Sites[0].Path
	position := slices.IndexFunc(l.Mods, func(mod Mod) bool { return mod.DescriptorPath == filePath })
	if position >= 0 && !l.Mods[position].IsExternal {
		editPart, facts = l.fixGameVersion(l.Mods[position])
	} else if file, ok := l.findScanned(filePath); ok {
		judged, isMod := l.newJudge(file.Origin)
		if !isMod || judged.mod.IsExternal {
			return Fix{}, false
		}

		editPart, facts = judged.fixFile(file, finding)
	}

	caret, ok := l.findCaret(editPart)
	if !ok {
		return Fix{}, false
	}

	label := check.Fix.Label
	for _, fact := range facts {
		label = strings.Replace(label, "{}", fact, 1)
	}

	return Fix{
		FileEdit: FileEdit{Label: label, Parts: []EditPart{editPart}}, IsGuess: check.Fix.IsGuess, Caret: caret,
	}, true
}

// BuildMissingTexts returns the edit that gives a mod the keys it has in English and not in another
// language, each with its English text to be translated, in the file that stands for the English
// one. The edit has no parts where no key is missing.
func (l *LoadOrder) BuildMissingTexts(origin string, language loc.Language) (FileEdit, error) {
	root := l.findRoot(origin)
	if !l.isOwnMod(origin) || root < 0 {
		return FileEdit{}, fmt.Errorf("the load order has no mod %q to write to", origin)
	}

	hasKey, err := l.readLocalizationKeys(root, language)
	if err != nil {
		return FileEdit{}, err
	}

	missing := map[string][]loc.Localization{}
	for _, file := range l.listScanned(origin) {
		isMissing := func(occurrence document.Occurrence) bool {
			return occurrence.Role == document.RoleLocalizes && !hasKey[occurrence.Key]
		}
		if file.Language != loc.BaseLanguage || !slices.ContainsFunc(file.index.ListFileOccurrences(file.File), isMissing) {
			continue
		}

		text, err := l.ReadText(file.Path)
		if err != nil {
			return FileEdit{}, err
		}

		target := loc.ToLanguageRelativePath(file.RelativePath, language)
		if target == file.RelativePath {
			target = install.ToLocalizationPath(l.Game, nameFromFolder(l.Mounts.Roots[root]), language)
		}

		_, localizations, _ := loc.Parse(text.Text, file.RelativePath)
		for _, localization := range localizations {
			if !hasKey[localization.Key] {
				hasKey[localization.Key] = true
				missing[target] = append(missing[target], localization)
			}
		}
	}

	edit := FileEdit{Label: fmt.Sprintf("Add the missing %s keys", language.Describe())}
	for _, target := range slices.Sorted(maps.Keys(missing)) {
		editPart, err := l.addLocalizations(l.Mounts.Roots[root], target, language, missing[target])
		if err != nil {
			return FileEdit{}, err
		}

		edit.Parts = append(edit.Parts, editPart)
	}

	return edit, nil
}

// readLocalizationKeys returns the localization keys that the root at a position has in a language.
// No index has every language, so it reads the files that may be of it.
func (l *LoadOrder) readLocalizationKeys(root int, language loc.Language) (map[string]bool, error) {
	keys := map[string]bool{}
	for _, file := range l.Mounts.ListRootFiles(root) {
		named, isNamed := loc.ResolveLanguage("", file.RelativePath)
		if file.Format != files.FormatLocalization || isNamed && named != language {
			continue
		}

		text, err := l.ReadText(file.Path)
		if err != nil {
			return nil, err
		}

		written, localizations, _ := loc.Parse(text.Text, file.RelativePath)
		if written != language {
			continue
		}

		for _, localization := range localizations {
			keys[localization.Key] = true
		}
	}

	return keys, nil
}

// addLocalizations returns the part of an edit that writes localizations at the end of a file,
// which it makes where there is none.
func (l *LoadOrder) addLocalizations(
	root files.Root, relativePath string, language loc.Language, localizations []loc.Localization,
) (EditPart, error) {
	filePath := files.Join(root.Folder, relativePath)
	text, err := l.ReadText(filePath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		text = files.NewText(relativePath, loc.ToText(language, localizations))

		return EditPart{Work: WorkCreate, Path: filePath, Text: &text}, nil
	case err != nil:
		return EditPart{}, err
	}

	added := loc.ToAddedText(text.Text, text.LineEnding, localizations)
	if strings.TrimSpace(text.Text) == "" {
		added = loc.ToText(language, localizations)
	}
	end := jomini.Span{Start: len(text.Text), End: len(text.Text)}

	return MakeTextEdit(filePath, text, []jomini.Edit{{Span: end, Text: added}}), nil
}

// fixGameVersion returns the edit that makes a mod's descriptor name the installed version, with
// that version, and an empty one where the descriptor cannot be read.
func (l *LoadOrder) fixGameVersion(mod Mod) (EditPart, []string) {
	text, err := l.ReadText(mod.DescriptorPath)
	if err != nil {
		return EditPart{}, nil
	}

	descriptor, err := install.ParseDescriptor(mod.DescriptorPath, text.Text)
	if err != nil {
		return EditPart{}, nil
	}

	descriptor.GameVersion = l.InstallVersion.ToDescriptorVersion()
	edits, err := install.EditDescriptor(mod.DescriptorPath, text.Text, descriptor)
	if err != nil || descriptor.GameVersion.String() == "" {
		return EditPart{}, nil
	}

	return MakeTextEdit(mod.DescriptorPath, text, edits.Edits), []string{descriptor.GameVersion.String()}
}

// fixFile returns the edit that fixes a finding of a file, with the facts of its label, and an
// empty one where there is none. The file is judged again, so a finding that is gone has none.
func (j *judge) fixFile(file scannedFile, finding document.Finding) (EditPart, []string) {
	found := j.judgeFile(file)
	same := slices.DeleteFunc(slices.Clone(found), func(other document.Finding) bool {
		return other.Check != finding.Check || !slices.Equal(other.Sentence, finding.Sentence)
	})
	text, err := j.ReadText(file.Path)
	if err != nil || len(same) == 0 {
		return EditPart{}, nil
	}

	switch {
	case same[0].Edit != nil:
		var edits []jomini.Edit
		for _, other := range same {
			edits = append(edits, *other.Edit)
		}

		return MakeTextEdit(file.Path, text, edits), []string{same[0].Key}

	case same[0].Database == schema.ValueLocalization:
		return j.addMissingKeys(file, found)
	}

	// A finding of what another mod has names no database, so no key is near.
	guess, ok := match.FindGuess(same[0].Key, slices.Values(j.ListKeys(same[0].Database, file.Path)))
	if !ok {
		return EditPart{}, nil
	}

	return MakeTextEdit(file.Path, text, replaceKey(text.Text, same, guess)), []string{guess}
}

// addMissingKeys returns the edit that adds each localization key a file's findings name, with an
// empty text, to the mod's own English file, with the facts of its label.
func (j *judge) addMissingKeys(file scannedFile, findings []document.Finding) (EditPart, []string) {
	var missing []loc.Localization
	for _, finding := range findings {
		isSame := func(other loc.Localization) bool { return other.Key == finding.Key }
		if finding.Database == schema.ValueLocalization && !slices.ContainsFunc(missing, isSame) {
			missing = append(missing, loc.Localization{Key: finding.Key})
		}
	}

	root, _ := j.Mounts.FindRoot(file.Path)
	relativePath := install.ToLocalizationPath(j.Game, nameFromFolder(root), loc.BaseLanguage)
	editPart, err := j.addLocalizations(root, relativePath, loc.BaseLanguage, missing)
	if err != nil {
		return EditPart{}, nil
	}

	added, target := missing[0].Key, path.Base(relativePath)
	if len(missing) > 1 {
		added = fmt.Sprintf("%d missing keys", len(missing))
	}
	if editPart.Work == WorkCreate {
		target += ", a new file"
	}

	return editPart, []string{added, target}
}

// replaceKey returns the edits that write another key in place of the one that findings name, at
// each of their sites.
func replaceKey(text string, findings []document.Finding, key string) []jomini.Edit {
	var edits []jomini.Edit
	lines := jomini.NewLines(text)
	for _, finding := range findings {
		span := jomini.ToSpan(text, lines, finding.Sites[0].Range)
		if text[span.Start:span.End] == finding.Key {
			edits = append(edits, jomini.Edit{Span: span, Text: key})
		}
	}

	return slices.Compact(edits)
}

// MakeTextEdit returns the part of an edit that changes a file's text by edits worked out for it,
// in order and none overlapping.
func MakeTextEdit(filePath string, text files.Text, edits []jomini.Edit) EditPart {
	return EditPart{
		Work: WorkEdit, Path: filePath, Edits: jomini.Edits{Hash: jomini.HashText(text.Text), Edits: edits},
	}
}

// findCaret returns the site a Fix's Caret has after the part of an edit that writes a text, and
// false for one that changes nothing.
func (l *LoadOrder) findCaret(editPart EditPart) (document.Site, bool) {
	var applied string
	var first jomini.Edit
	switch {
	case editPart.Text != nil:
		applied, first.Text = editPart.Text.Text, editPart.Text.Text
	case len(editPart.Edits.Edits) == 0:
		return document.Site{}, false
	default:
		text, err := l.ReadText(editPart.Path)
		if err != nil {
			return document.Site{}, false
		}

		if applied, err = editPart.Edits.Apply(text.Text); err != nil {
			return document.Site{}, false
		}

		first = editPart.Edits.Edits[0]
	}

	before, _, hasEmptyText := strings.Cut(first.Text, `""`)
	offset := len(before) + 1
	if !hasEmptyText {
		offset = len(strings.TrimRight(first.Text, " \r\n"))
		// A value is written a space after its key's operator.
		if strings.HasPrefix(first.Text[offset:], " ") {
			offset++
		}
	}

	caret := jomini.Span{Start: first.Span.Start + offset, End: first.Span.Start + offset}

	return document.Site{Path: editPart.Path, Range: jomini.ToRange(applied, jomini.NewLines(applied), caret)}, true
}
