package editor

import (
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
)

// DescribeCaret returns what stands at a line and a column of a file, both as an editor counts
// them, in the file's text as it is typed: the word there, PMT's hover card of it, the definition
// it names and the keys around it. A date is said in the calendar of the file's mod. The hover
// card, the word's menu, go to definition and the tip all read this one answer.
func (s *Service) DescribeCaret(path string, line, column int) (loadorder.Caret, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.Caret{}, err
	}

	calendar := findCalendar(open, path)
	describe := func(date jomini.GameDate) string { return describeDate(calendar, date) }

	return open.LoadOrder.DescribeCaret(path, line, column, describe), nil
}

// ListReferences returns every place that refers to a definition, for a peek. askedFrom is the
// path of the file the key is written in, whose own definitions stand before every other, and ""
// for none.
func (s *Service) ListReferences(database, definitionKey, askedFrom string) ([]loadorder.Reference, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	return open.LoadOrder.ListReferences(database, definitionKey, askedFrom), nil
}
