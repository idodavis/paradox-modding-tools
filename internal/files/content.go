package files

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/sergi/go-diff/diffmatchpatch"
	"golang.org/x/text/encoding/charmap"
)

// bom is UTF-8's byte order mark.
const bom = "\xEF\xBB\xBF"

// An Encoding is how a text file is stored.
type Encoding string

// The encodings a text file is read in and written back in.
const (
	EncodingUTF8        Encoding = "utf-8"
	EncodingUTF8BOM     Encoding = "utf-8-bom"
	EncodingWindows1252 Encoding = "windows-1252"
)

// ErrBinary is the error for a file that is not read as text: one with a NUL byte near its start,
// or one too large to be text.
var ErrBinary = errors.New("binary")

// A Text is a file's text with what it came with, so that it is written back the same.
type Text struct {
	Text     string   `json:"text"`
	Encoding Encoding `json:"encoding"`

	// LineEnding is what the text's lines end with: CRLF where any of them ends so, else LF. A
	// line added to the text ends with it.
	LineEnding string `json:"lineEnding"`

	// ContentHash is the SHA-256, in hex, of the content the text was decoded from, and "" for a
	// text that was not.
	ContentHash string `json:"contentHash"`
}

// ReadText reads a text file. It returns an error that wraps ErrBinary for a binary file or one
// over 32 MB.
func ReadText(path string) (Text, error) {
	const limit = 32 << 20

	file, err := os.Open(path)
	if err != nil {
		return Text{}, err
	}
	// A file that is only read loses nothing where it fails to close.
	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return Text{}, err
	}
	if stat.Size() > limit {
		return Text{}, fmt.Errorf("%s is over %d bytes: %w", path, limit, ErrBinary)
	}

	content, err := io.ReadAll(file)
	if err != nil {
		return Text{}, err
	}
	if isBinary(content) {
		return Text{}, fmt.Errorf("%s holds a NUL byte: %w", path, ErrBinary)
	}

	return DecodeText(content), nil
}

// NewText returns the text of a file not on disk yet, in the encoding the format of its relative
// path is written in.
func NewText(relativePath, text string) Text {
	return Text{Text: text, Encoding: Classify(relativePath).DefaultEncoding(), LineEnding: "\n"}
}

// DecodeText decodes a file's content: as UTF-8 with its byte order mark where it opens with one,
// as UTF-8 where it is valid, and as Windows-1252 where it is not.
func DecodeText(content []byte) Text {
	text := Text{ContentHash: hashContent(content)}

	switch {
	case bytes.HasPrefix(content, []byte(bom)):
		text.Text, text.Encoding = string(content[len(bom):]), EncodingUTF8BOM

	case utf8.Valid(content):
		text.Text, text.Encoding = string(content), EncodingUTF8

	default:
		// Windows-1252 decodes every byte, so it gives no error.
		decoded, _ := charmap.Windows1252.NewDecoder().Bytes(content)
		text.Text, text.Encoding = string(decoded), EncodingWindows1252
	}

	text.LineEnding = "\n"
	if strings.Contains(text.Text, "\r\n") {
		text.LineEnding = "\r\n"
	}

	return text
}

// Encode returns the text's content in its encoding. Windows-1252 writes a character it cannot
// hold as ?, and WriteText refuses a text with one.
func (t Text) Encode() []byte {
	switch t.Encoding {
	case EncodingUTF8BOM:
		return []byte(bom + t.Text)

	case EncodingWindows1252:
		content := make([]byte, 0, len(t.Text))
		for _, r := range t.Text {
			encoded, ok := charmap.Windows1252.EncodeRune(r)
			if !ok {
				encoded = '?'
			}

			content = append(content, encoded)
		}

		return content
	}

	return []byte(t.Text)
}

// Hash returns the hash of the text's content in its encoding. It is the ContentHash for as long as
// the text is the one that was decoded.
func (t Text) Hash() string { return hashContent(t.Encode()) }

// listMissingLetters returns the letters of a Windows-1252 text that its encoding lacks, each once,
// and none for a text in UTF-8.
func (t Text) listMissingLetters() []string {
	if t.Encoding != EncodingWindows1252 {
		return nil
	}

	var letters []string
	for _, r := range t.Text {
		_, ok := charmap.Windows1252.EncodeRune(r)
		if !ok && !slices.Contains(letters, string(r)) {
			letters = append(letters, string(r))
		}
	}

	return letters
}

func hashContent(content []byte) string {
	hash := sha256.Sum256(content)

	return hex.EncodeToString(hash[:])
}

// A TableRow is one row of a table file.
type TableRow struct {
	// Key is the row's first column, and Start its offset in the text.
	Key   string
	Start int

	// Line is the row's line, from 0.
	Line int
}

// ListTableRows returns the rows of a table file's text, in their order. It passes over a row whose
// first column is empty or opens with #.
func ListTableRows(text string) []TableRow {
	var rows []TableRow
	start, line := 0, 0

	for textLine := range strings.Lines(text) {
		column, _, _ := strings.Cut(strings.TrimRight(textLine, "\r\n"), ";")
		if column != "" && !strings.HasPrefix(column, "#") {
			rows = append(rows, TableRow{Key: column, Start: start, Line: line})
		}

		start += len(textLine)
		line++
	}

	return rows
}

// A Hunk is one run of changed lines: the lines it removes from the text before and the lines it
// adds in their place. Each line keeps its line ending.
type Hunk struct {
	// BeforeLine and AfterLine are where the hunk starts in each text, as lines counted from 1.
	BeforeLine int `json:"beforeLine"`
	AfterLine  int `json:"afterLine"`

	Removed []string `json:"removed"`
	Added   []string `json:"added"`
}

// ListHunks returns what two texts differ by, as hunks in the order of their lines. A line that
// differs only in its ending is changed.
func ListHunks(before, after string) []Hunk {
	// go-diff's line mode turns each line into one rune, so that the texts are compared by lines.
	diff := diffmatchpatch.New()
	beforeRunes, afterRunes, lines := diff.DiffLinesToRunes(before, after)
	pieces := diff.DiffCharsToLines(diff.DiffMainRunes(beforeRunes, afterRunes, false), lines)

	var hunks []Hunk
	beforeLine, afterLine, open := 1, 1, false

	for _, piece := range pieces {
		pieceLines := slices.Collect(strings.Lines(piece.Text))
		if piece.Type == diffmatchpatch.DiffEqual {
			beforeLine += len(pieceLines)
			afterLine += len(pieceLines)
			open = false

			continue
		}

		if !open {
			hunks = append(hunks, Hunk{BeforeLine: beforeLine, AfterLine: afterLine})
			open = true
		}

		hunk := &hunks[len(hunks)-1]
		if piece.Type == diffmatchpatch.DiffDelete {
			hunk.Removed = append(hunk.Removed, pieceLines...)
			beforeLine += len(pieceLines)
		} else {
			hunk.Added = append(hunk.Added, pieceLines...)
			afterLine += len(pieceLines)
		}
	}

	return hunks
}

// CountLines returns how many lines hunks add and remove.
func CountLines(hunks []Hunk) (added, removed int) {
	for _, hunk := range hunks {
		added += len(hunk.Added)
		removed += len(hunk.Removed)
	}

	return added, removed
}

// WriteText writes a text to a file in its encoding, replacing the file whole or not at all. It
// writes nothing and returns an error where Windows-1252 lacks a letter of the text.
func WriteText(path string, text Text) error {
	const namedLimit = 5

	if letters := text.listMissingLetters(); len(letters) > 0 {
		if len(letters) > namedLimit {
			letters = append(letters[:namedLimit], "…")
		}

		return fmt.Errorf("%s: Windows-1252 has no %s: save it as UTF-8",
			filepath.Base(path), strings.Join(letters, ", "))
	}

	return WriteContent(path, text.Encode())
}

// WriteContent writes content to a file, making its folder first. It replaces the file whole or not
// at all.
func WriteContent(path string, content []byte) error {
	return writeWhole(path, func(file io.Writer) error {
		_, err := file.Write(content)

		return err
	})
}

// ReadJSON reads the JSON a file keeps into a value. A file that is not there leaves the value as
// it was and is no error.
func ReadJSON(path string, value any) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	return json.Unmarshal(content, value)
}

// WriteJSON writes a value to a file as JSON a person can read, as WriteContent writes.
func WriteJSON(path string, value any) error {
	content, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	return WriteContent(path, append(content, '\n'))
}

// Move moves a file or a folder to a new path, making the folder it goes in first. It returns an
// error that wraps fs.ErrExist where something else is at the new path. Another spelling of the
// path in letter case is the path itself where the disk takes both for one. From one disk to
// another it copies and then deletes, and where the delete fails the copy stays.
func Move(path, newPath string) error {
	onDisk, err := os.Stat(path)
	if err != nil {
		return err
	}

	if other, err := os.Stat(newPath); err == nil && os.SameFile(onDisk, other) {
		return os.Rename(path, newPath)
	}

	if err := verifyMissing(newPath); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return err
	}

	err = os.Rename(path, newPath)
	isOtherDisk := !strings.EqualFold(filepath.VolumeName(path), filepath.VolumeName(newPath))
	if !isOtherDisk && !errors.Is(err, syscall.EXDEV) {
		return err
	}

	if err := Copy(path, newPath); err != nil {
		return err
	}

	return os.RemoveAll(path)
}

// Copy copies a file, or a folder with all below it, to a new path, making the folder it goes in
// first. It returns an error that wraps fs.ErrExist where something is at the new path. A copy
// that fails leaves nothing there.
func Copy(path, newPath string) error {
	if err := verifyMissing(newPath); err != nil {
		return err
	}

	if IsFolder(path) {
		if err := os.CopyFS(newPath, os.DirFS(path)); err != nil {
			return errors.Join(err, os.RemoveAll(newPath))
		}

		return nil
	}

	copied, err := os.Open(path)
	if err != nil {
		return err
	}
	// A file that is only read loses nothing where it fails to close.
	defer func() { _ = copied.Close() }()

	return writeWhole(newPath, func(file io.Writer) error {
		_, err := io.Copy(file, copied)

		return err
	})
}

// verifyMissing returns an error that wraps fs.ErrExist where something is at a path.
func verifyMissing(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: %w", path, fs.ErrExist)
	}

	return nil
}

// ReadGob fills a value from a file that WriteGob wrote, and marks the file as used now. It returns
// an error where the file cannot be read or holds another type, and the value may then be filled
// in part.
func ReadGob(path string, value any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	// A file that is only read loses nothing where it fails to close.
	defer func() { _ = file.Close() }()

	if err := DecodeGob(file, value); err != nil {
		return err
	}

	// A file whose mark cannot be set is read all the same, and is cleared sooner at worst.
	now := time.Now()
	_ = os.Chtimes(path, now, now)

	return nil
}

// DecodeGob fills a value from the content of a file that WriteGob wrote, as ReadGob does.
func DecodeGob(content io.Reader, value any) error {
	reader, err := gzip.NewReader(content)
	if err != nil {
		return err
	}

	return gob.NewDecoder(reader).Decode(value)
}

// WriteGob writes a value to a file as gob through gzip, making the file's folder first. It
// replaces the file whole or not at all. Only a value's exported fields are written.
func WriteGob(path string, value any) error {
	return writeWhole(path, func(file io.Writer) error {
		// Only a level gzip does not know is an error.
		content, _ := gzip.NewWriterLevel(file, gzip.BestSpeed)

		return errors.Join(gob.NewEncoder(content).Encode(value), content.Close())
	})
}

// ClearUnused deletes every file below a folder that WriteGob wrote and that neither it nor ReadGob
// has touched for the given time. Any other file stays, and so do the folders. A folder that is
// not there holds none.
func ClearUnused(folder string, unusedFor time.Duration) error {
	// Every file that WriteGob writes is given this extension by its caller.
	const gobExtension = ".gob"

	oldest := time.Now().Add(-unusedFor)

	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != gobExtension {
			return err
		}

		if stat, err := entry.Info(); err != nil || stat.ModTime().After(oldest) {
			return err
		}

		return os.Remove(path)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}

// writeWhole writes a file through a copy beside it, which then takes the file's place, so that a
// write that fails leaves the file as it was.
func writeWhole(path string, write func(file io.Writer) error) error {
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}

	temporary, err := os.CreateTemp(folder, filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	err = errors.Join(write(temporary), temporary.Close())
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(temporary.Name()))
	}

	return nil
}

// isBinary reports whether content holds a NUL byte in its first kilobyte.
func isBinary(content []byte) bool {
	return slices.Contains(content[:min(len(content), 1024)], 0)
}
