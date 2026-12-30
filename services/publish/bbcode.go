package publish

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var (
	steamElements = map[string]struct {
		element string
		block   bool
		address bool
		aliases []string
	}{
		"h1":      {"h1", true, false, nil},
		"h2":      {"h2", true, false, nil},
		"h3":      {"h3", true, false, nil},
		"quote":   {"blockquote", true, false, nil},
		"hr":      {"hr", true, false, nil},
		"list":    {"ul", true, false, nil},
		"olist":   {"ol", true, false, nil},
		"*":       {"li", true, false, nil},
		"table":   {"table", true, false, nil},
		"tr":      {"tr", true, false, nil},
		"th":      {"th", true, false, nil},
		"td":      {"td", true, false, nil},
		"b":       {"b", false, false, []string{"strong"}},
		"i":       {"i", false, false, []string{"em"}},
		"u":       {"u", false, false, nil},
		"strike":  {"s", false, false, []string{"del", "strike"}},
		"spoiler": {"mark", false, false, nil},
		"url":     {"a", false, true, nil},
	}

	steamLiterals = []struct {
		tag     string
		element string
		block   bool
		regexp  *regexp.Regexp
		html    [2]string
	}{
		{
			"noparse", "", false,
			regexp.MustCompile(`(?is)\[noparse\](.*?)\[/noparse\]`),
			[2]string{"", ""},
		},
		{
			"code", "pre", true,
			regexp.MustCompile(`(?is)(?:\r?\n)?\[code\](?:\r?\n)?(.*?)(?:\r?\n)?\[/code\](?:\r?\n)?`),
			[2]string{"<pre>", "</pre>"},
		},
		{
			"img", "img", false,
			regexp.MustCompile(`(?is)\[img\](.*?)\[/img\]`),
			[2]string{`<img alt="" src="`, `">`},
		},
	}

	bbcodeTag  = regexp.MustCompile(`(?i)\[(/?)([a-z0-9*]+)(?:[= ]([^\]]*))?\]`)
	listEnds   = []string{"*", "/list", "/olist"}
	webAddress = regexp.MustCompile(`(?i)^https?://`)
)

// ToBBCode converts editor HTML into Steam Workshop BBCode, wrapping literal tag text in noparse.
func (s *Service) ToBBCode(htmlText string) string {
	doc, err := html.Parse(strings.NewReader(htmlText))
	if err != nil {
		return ""
	}

	var bbcode strings.Builder
	writeChildren(&bbcode, doc)

	return strings.TrimRight(bbcode.String(), "\n")
}

// ToHTML renders Steam Workshop BBCode as safe HTML for previewing.
func (s *Service) ToHTML(bbcode string) string {
	text := html.EscapeString(strings.ReplaceAll(bbcode, "\r\n", "\n"))
	for _, literal := range steamLiterals {
		text = literal.regexp.ReplaceAllStringFunc(text, func(match string) string {
			content := literal.regexp.FindStringSubmatch(match)[1]

			return literal.html[0] + strings.ReplaceAll(content, "[", "&#91;") + literal.html[1]
		})
	}

	var drawn strings.Builder
	start, closed := 0, false
	for _, match := range bbcodeTag.FindAllStringSubmatchIndex(text, -1) {
		parts := bbcodeTag.FindStringSubmatch(text[match[0]:match[1]])
		name := parts[1] + strings.ToLower(parts[2])
		row, ok := steamElements[strings.ToLower(parts[2])]
		drawn.WriteString(trimBlockBreaks(text[start:match[0]], closed, name, ok && row.block))
		drawn.WriteString(drawBBCodeTag(parts))
		start, closed = match[1], ok && row.block && parts[1] != ""
	}

	drawn.WriteString(trimBlockBreaks(text[start:], closed, "", false))

	return strings.ReplaceAll(drawn.String(), "\n", "<br>")
}

func writeChildren(bbcode *strings.Builder, parent *html.Node) {
	for node := range parent.ChildNodes() {
		switch {
		case node.Type == html.TextNode:
			writeBBCodeText(bbcode, node.Data)

		case node.Type != html.ElementNode:

		case node.DataAtom == atom.Br:
			bbcode.WriteString("\n")

		case node.DataAtom == atom.P:
			if node.PrevSibling != nil {
				writeLineBreak(bbcode)
			}

			if node.FirstChild == nil && (node.PrevSibling != nil || node.NextSibling != nil) {
				bbcode.WriteString("\n")
			}

			writeChildren(bbcode, node)

		default:
			writeElement(bbcode, node)
		}
	}
}

func writeBBCodeText(bbcode *strings.Builder, text string) {
	bbcode.WriteString(bbcodeTag.ReplaceAllStringFunc(text, func(match string) string {
		if !isDrawnTag(strings.ToLower(bbcodeTag.FindStringSubmatch(match)[2])) {
			return match
		}

		return "[noparse]" + match + "[/noparse]"
	}))
}

func isDrawnTag(name string) bool {
	if _, ok := steamElements[name]; ok {
		return true
	}

	for _, row := range steamLiterals {
		if row.tag == name {
			return true
		}
	}

	return false
}

func writeLineBreak(bbcode *strings.Builder) {
	if text := bbcode.String(); text != "" && !strings.HasSuffix(text, "\n") {
		bbcode.WriteString("\n")
	}
}

func writeElement(bbcode *strings.Builder, node *html.Node) {
	tag, isBlock, isLiteral, ok := lookupBBCodeTag(node.Data)
	if !ok {
		writeChildren(bbcode, node)

		return
	}

	if isBlock {
		writeLineBreak(bbcode)
	}

	fmt.Fprintf(bbcode, "[%s", tag)
	argument := cmp.Or(lookupHTMLAttribute(node, "href"), lookupHTMLAttribute(node, "title"))
	if argument != "" && !isLiteral {
		fmt.Fprintf(bbcode, "=%s", argument)
	}

	bbcode.WriteString("]")

	switch {
	case node.DataAtom == atom.Img:
		bbcode.WriteString(lookupHTMLAttribute(node, "src"))

	case isLiteral:
		if isBlock {
			bbcode.WriteString("\n")
		}

		for descendant := range node.Descendants() {
			switch {
			case descendant.Type == html.TextNode:
				bbcode.WriteString(descendant.Data)

			case descendant.DataAtom == atom.Br:
				bbcode.WriteString("\n")
			}
		}

		if isBlock {
			bbcode.WriteString("\n")
		}

	default:
		writeChildren(bbcode, node)
	}

	if tag != "*" {
		fmt.Fprintf(bbcode, "[/%s]", tag)
	}

	if isBlock {
		bbcode.WriteString("\n")
	}
}

func lookupHTMLAttribute(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}

	return ""
}

func lookupBBCodeTag(element string) (tag string, isBlock, isLiteral, ok bool) {
	for name, row := range steamElements {
		if row.element == element || slices.Contains(row.aliases, element) {
			return name, row.block, false, true
		}
	}

	for _, row := range steamLiterals {
		if row.element == element {
			return row.tag, row.block, true, true
		}
	}

	return "", false, false, false
}

func trimBlockBreaks(text string, closed bool, next string, isBlock bool) string {
	trimmed := text
	if closed {
		trimmed = strings.TrimPrefix(trimmed, "\n")
	}

	if !isBlock || !strings.HasSuffix(trimmed, "\n") {
		return trimmed
	}

	blank := strings.HasSuffix(trimmed, "\n\n") || (trimmed == "\n" && text != trimmed)
	if slices.Contains(listEnds, next) || (!strings.HasPrefix(next, "/") && !blank) {
		return strings.TrimSuffix(trimmed, "\n")
	}

	return trimmed
}

func drawBBCodeTag(parts []string) string {
	row, ok := steamElements[strings.ToLower(parts[2])]
	if !ok {
		return parts[0]
	}

	argument := parts[3]
	switch {
	case parts[1] != "":
		return "</" + row.element + ">"

	case row.address && !webAddress.MatchString(argument):
		return ""

	case row.address:
		return "<" + row.element + ` href="` + argument + `">`

	case argument != "":
		return "<" + row.element + ` title="` + argument + `">`
	}

	return "<" + row.element + ">"
}
