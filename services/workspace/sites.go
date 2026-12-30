package workspace

import (
	"cmp"
	"strings"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
)

// Edit is one change to a file's text in Monaco's range form.
type Edit struct {
	Range jomini.Range `json:"range"`
	Text  string       `json:"text"`
}

// Site is one spot in a file that an answer points at.
type Site struct {
	Place Place `json:"place"`

	// Line counts from 1. Range and Text stay empty when the answer did not read the file.
	Line  int          `json:"line"`
	Range jomini.Range `json:"range"`
	Text  string       `json:"text,omitempty"`

	// Kept reports whether the game keeps the definition, and Reason why.
	Kept   bool                 `json:"kept"`
	Reason lang.WinnerReasonKey `json:"reason,omitempty"`

	// Label is the winner reason in words, or why the file is hidden.
	Label   string   `json:"label,omitempty"`
	Defines []string `json:"defines,omitempty"`

	// Holder is the enclosing definition key for a nested copy in a database that keeps every copy.
	Holder string `json:"holder,omitempty"`
}

// DescribeHiding returns why the game does not read place's file, or "" when it reads it.
func (w *Workspace) DescribeHiding(place Place) string {
	row, _ := facts.LookupLabel("hiding." + string(place.Hiding))

	return strings.ReplaceAll(row.Label, "{mod}", w.DescribeMod(place.Hider))
}

// ToSite converts an occurrence handle in modIndex into a Site without reading its file.
func ToSite(ws *Workspace, modIndex *index.Index, site index.Site) Site {
	return Site{
		Place: ws.Locate(modIndex.File(site).Path),
		Line:  int(modIndex.Occurrence(site).Line) + 1,
	}
}

// ResolveSites converts a key's definition occurrences into Sites and resolves whether winner keeps
// each copy and why.
func ResolveSites(
	ws *Workspace,
	modIndex *index.Index,
	definitions []index.Site,
	winner *index.Winner,
) []Site {
	sites := make([]Site, len(definitions))
	for position, definition := range definitions {
		site := ToSite(ws, modIndex, definition)
		site.Holder = findHolder(ws, modIndex, definition)
		if winner != nil {
			resolved := modIndex.ResolveSite(*winner, definition)
			site.Kept, site.Reason = resolved.Kept, resolved.Reason
		}

		site.Label = cmp.Or(ws.DescribeHiding(site.Place), lang.LookupWinnerReasonLabel(site.Reason))
		sites[position] = site
	}

	return sites
}

func findHolder(ws *Workspace, modIndex *index.Index, definition index.Site) string {
	database := ws.Schema.Databases[modIndex.ToReference(definition).Database]
	holder, nested := modIndex.FindDefinition(definition)
	if database == nil || !database.WinnerRule.KeepsEvery() || !nested {
		return ""
	}

	return modIndex.ToReference(holder).Name
}

// LocateSpan returns the Site of span in text with its Monaco range and the text of its line.
func LocateSpan(place Place, text string, lines jomini.Lines, span jomini.Span) Site {
	line := lines.ToPosition(span.Start).Line
	row := lines.LineSpan(line)

	return Site{
		Place: place,
		Line:  line + 1,
		Range: jomini.ToRange(text, lines, span),
		Text:  text[row.Start:row.End],
	}
}

// ToEdits converts byte-span jomini edits over text into Monaco range edits.
func ToEdits(text string, lines jomini.Lines, edits []jomini.Edit) []Edit {
	converted := make([]Edit, len(edits))
	for position, edit := range edits {
		converted[position] = Edit{
			Range: jomini.ToRange(text, lines, edit.Span),
			Text:  edit.Text,
		}
	}

	return converted
}
