package document

import (
	"hash/fnv"
	"io"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// walkLocalizations walks a localization file: an occurrence for each key it localizes and for
// each key a text refers to, and a finding for each thing wrong with the file itself, its lines
// and the data functions its texts call.
func (w *walk) walkLocalizations(encoding files.Encoding) {
	language, localizations, parseErrors := loc.Parse(w.text, w.file.Path)
	w.document.Language = language
	w.findParseErrors(parseErrors)

	// What is wrong with the whole file is found at its first line.
	first := w.lines.Span(0)
	if encoding != files.EncodingUTF8BOM {
		w.find("missing-byte-order-mark", first)
	}

	// Parse gives the header's language where the file has one, so another than the name's is the
	// header's.
	if named, ok := loc.FindSuffixLanguage(w.file.Path); ok && language != named {
		w.find("header-of-another-language", first, string(named), string(language))
	}

	for _, localization := range localizations {
		w.holder = w.addOccurrence(Occurrence{
			Database: schema.ValueLocalization, Key: localization.Key, Role: RoleLocalizes,
			Site: w.makeSite(localization.KeySpan), Holder: noHolder, Hash: hashText(localization.Text),
		}).Position

		for _, segment := range localization.Segments {
			w.walkSegment(segment, localization.Key)
		}
	}

	w.holder = noHolder
}

// segmentDatabases holds the database a key that a text writes is of, by the class of its segment.
var segmentDatabases = map[loc.SegmentClass]string{
	loc.SegmentKey:    schema.ValueLocalization,
	loc.SegmentFormat: schema.TextFormatting,
	loc.SegmentIcon:   schema.TextIcons,
}

// walkSegment adds a reference for each key a segment of a localization's text names. A data call
// that is one key alone names a game concept, as [culture|E] does. One without the E may be the
// game's own word, as a saved scope's is, but where the key begins as every concept's does.
func (w *walk) walkSegment(segment loc.Segment, localizationKey string) {
	for _, key := range loc.ListKeys(segment) {
		w.addReference(segmentDatabases[key.SegmentClass], key.TextSpan, localizationKey)
	}

	if segment.DataCall == nil {
		return
	}

	w.walkDataCall(*segment.DataCall, localizationKey)
	database, ok := w.schema.Databases["game_concepts"]
	step := segment.DataCall.Steps[0]
	if !ok || len(segment.DataCall.Steps) > 1 || len(step.Arguments) > 0 {
		return
	}

	hasPrefix := database.KeyPrefix != "" && strings.HasPrefix(step.Text, database.KeyPrefix)
	w.isOptional = !hasPrefix && !strings.ContainsAny(segment.DataCall.Suffix, "Ee")
	w.addReference(database.Key, step.Span, localizationKey)
	w.isOptional = false
}

// walkTableRows adds the occurrence that defines each row of a table file that is a database, at
// the row's first column. A table file that is none gives nothing.
func (w *walk) walkTableRows() {
	database, ok := w.schema.FindFileDatabase(w.file.PathBelowStage())
	if !ok {
		return
	}

	for _, tableRow := range files.ListTableRows(w.text) {
		span := jomini.Span{Start: tableRow.Start, End: tableRow.Start + len(tableRow.Key)}
		w.addOccurrence(Occurrence{
			Database: database.Key, Key: tableRow.Key, Role: RoleDefines, Site: w.makeSite(span), Holder: noHolder,
			Hash: hashText(w.text[span.End:w.lines.Span(tableRow.Line).End]),
		})
	}
}

// hashText returns the hash of what a localization or a table row says after its key.
func hashText(text string) uint64 {
	hash := fnv.New64a()
	_, _ = io.WriteString(hash, text) // a hash's Write never returns an error

	return hash.Sum64()
}

// findMisspelledFolder adds a finding for a file below a localisation folder, spelled the British
// way. The games never read the folder, so the file is no localization file and nothing else of
// it is walked.
func (w *walk) findMisspelledFolder() {
	folders := strings.Split(strings.ToLower(w.file.PathBelowStage()), "/")
	if slices.Contains(folders[:len(folders)-1], loc.MisspelledFolder) {
		w.find("wrong-localization-folder", w.lines.Span(0), loc.LocalizationFolder, loc.MisspelledFolder)
	}
}

// walkDataCall adds a reference for each definition a data call names by its key, and a finding for
// each data function that its data type does not have. fieldKey is the key the data call is given
// to.
func (w *walk) walkDataCall(dataCall jomini.DataCall, fieldKey string) {
	for dataType, step := range w.schema.ListUnknownDataFunctions(dataCall) {
		w.find("unknown-data-function", step.Span, dataType.Key, step.Text)
	}

	for function, key := range w.schema.ListDataCallKeys(dataCall) {
		w.addReference(function.Value, key, fieldKey)
	}
}
