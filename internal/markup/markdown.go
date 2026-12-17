package markup

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// markdown reads Markdown as GitHub does, with the HTML written in it, which ParseHTML then cuts
// down. Each heading gets an ID from its words, so that a link inside the text finds it.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

// ParseMarkdown returns the article of a Markdown text.
func ParseMarkdown(text string, options ArticleOptions) (Article, error) {
	var written bytes.Buffer
	if err := markdown.Convert([]byte(text), &written); err != nil {
		return Article{}, err
	}

	return ParseHTML(written.String(), options)
}
