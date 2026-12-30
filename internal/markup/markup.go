// Package markup makes an article of what others wrote: a wiki's page, a digest's notes, a
// release's notes. It keeps the text with its headings, lists, tables, code and links, and leaves
// out what only the place it came from needs: pictures, boxes, contents, references. What it keeps
// is safe to put in a page.
//
// An error is one of a text nested too deep to read, or of an address that is none.
package markup

import (
	"bytes"
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// An Article is a text as a page shows it.
type Article struct {
	HTML     string    `json:"html"`
	Headings []Heading `json:"headings"`

	// Text is the article's words alone, to search in.
	Text string `json:"-"`
}

// A Heading is a heading of an article, and the place a link to it leads to.
type Heading struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ArticleOptions are what an article is made with.
type ArticleOptions struct {
	// Address is where the text was read, from which its links are made whole. Where it is "", a
	// link that names no server is its words alone.
	Address string

	// Opens returns what of the app the link to an address opens, which the link then has as its
	// data-opens, and "" where it opens in the browser alone. It may be nil.
	Opens func(address *url.URL) string

	// TopHeadingLevel is the level the article's highest heading gets, and the others move with it.
	// At 0 each keeps its own.
	TopHeadingLevel int

	// IDPrefix begins every ID of the article, so that several can stand on one page.
	IDPrefix string
}

// ParseHTML returns the article of a page's HTML.
func ParseHTML(text string, options ArticleOptions) (Article, error) {
	address, err := url.Parse(options.Address)
	if err != nil {
		return Article{}, err
	}

	parent := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(text), parent)
	if err != nil {
		return Article{}, err
	}

	root := &html.Node{Type: html.DocumentNode}
	for _, node := range nodes {
		root.AppendChild(node)
	}

	trim(root)
	arrangeSections(root)
	targets := resolveLinks(root, address, options)
	article := Article{Headings: fillHeadings(root, options)}
	finish(root, targets, options.IDPrefix)

	var written, words strings.Builder
	if err := html.Render(&written, root); err != nil {
		return Article{}, err
	}
	writeText(&words, root)
	article.HTML, article.Text = strings.TrimSpace(written.String()), strings.TrimSpace(words.String())

	return article, nil
}

// An elementRule says what an article does with an element. One with no rule gives way to what is
// inside it.
type elementRule uint8

const (
	removeElement elementRule = iota + 1 // it goes with all that is inside it
	keepHeading
	keepBlock  // what is inside it stands apart from what is around it
	keepInline // it stands in a line of text
)

var elementRules = map[atom.Atom]elementRule{
	atom.H1: keepHeading, atom.H2: keepHeading, atom.H3: keepHeading,
	atom.H4: keepHeading, atom.H5: keepHeading, atom.H6: keepHeading,

	atom.P: keepBlock, atom.Blockquote: keepBlock, atom.Pre: keepBlock, atom.Hr: keepBlock, atom.Br: keepBlock,
	atom.Ul: keepBlock, atom.Ol: keepBlock, atom.Li: keepBlock,
	atom.Dl: keepBlock, atom.Dt: keepBlock, atom.Dd: keepBlock,
	atom.Table: keepBlock, atom.Caption: keepBlock, atom.Thead: keepBlock, atom.Tbody: keepBlock,
	atom.Tfoot: keepBlock, atom.Tr: keepBlock, atom.Th: keepBlock, atom.Td: keepBlock,
	atom.Details: keepBlock, atom.Summary: keepBlock,

	atom.A: keepInline, atom.Code: keepInline, atom.Kbd: keepInline, atom.Wbr: keepInline,
	atom.B: keepInline, atom.Strong: keepInline, atom.I: keepInline, atom.Em: keepInline,
	atom.S: keepInline, atom.Del: keepInline, atom.Small: keepInline,
	atom.Sup: keepInline, atom.Sub: keepInline,

	atom.Img: removeElement, atom.Figure: removeElement, atom.Svg: removeElement, atom.Math: removeElement,
	atom.Audio: removeElement, atom.Video: removeElement, atom.Canvas: removeElement, atom.Object: removeElement,
	atom.Iframe: removeElement, atom.Script: removeElement, atom.Noscript: removeElement, atom.Style: removeElement,
	atom.Template: removeElement, atom.Head: removeElement, atom.Title: removeElement, atom.Nav: removeElement,
	atom.Button: removeElement, atom.Select: removeElement, atom.Textarea: removeElement,
}

// trim removes what an article leaves out below a node, and puts what is inside an element it has
// no rule for in the element's place. The ID of such an element stays there as an anchor.
func trim(parent *html.Node) {
	for _, child := range slices.Collect(parent.ChildNodes()) {
		if child.Type == html.TextNode {
			continue
		}
		if child.Type != html.ElementNode || isLeftOut(child) {
			parent.RemoveChild(child)

			continue
		}

		trim(child)
		takeAnchor(child)

		needsWords := child.DataAtom == atom.P || child.DataAtom == atom.Sup || levelOf(child) > 0
		switch {
		case elementRules[child.DataAtom] == 0:
			unwrap(child)
		case needsWords && isBlank(child):
			removeBlank(child)
		}
	}
}

// isLeftOut reports whether an article leaves out an element with all that is inside it.
func isLeftOut(node *html.Node) bool {
	// These are the classes of the wikis' program and of their templates. The three games' wikis
	// have the same.
	classes := []string{
		"navbox", "infobox", "eu4box", "thumb", "noprint", "metadata", "reference", "references",
		"mw-editsection", "toc",
	}

	id := LookupAttribute(node, "id")
	isCitation := strings.HasPrefix(id, "cite_note") || strings.HasPrefix(id, "cite_ref")
	isWayUp := node.DataAtom == atom.A && strings.HasSuffix(LookupAttribute(node, "href"), "#top") ||
		node.DataAtom == atom.Div && strings.TrimSpace(textOf(node)) == "[top]"
	if elementRules[node.DataAtom] == removeElement || isCitation || isWayUp || id == "toc" {
		return true
	}

	return slices.ContainsFunc(strings.Fields(LookupAttribute(node, "class")), func(name string) bool {
		return slices.Contains(classes, name)
	})
}

// takeAnchor gives a heading that has no ID that of the last anchor inside it, which is the one the
// wikis' links lead to. It does nothing for another element.
func takeAnchor(heading *html.Node) {
	if levelOf(heading) == 0 || LookupAttribute(heading, "id") != "" {
		return
	}

	for _, child := range slices.Backward(slices.Collect(heading.ChildNodes())) {
		if child.DataAtom == atom.Span {
			heading.Attr = child.Attr
			heading.RemoveChild(child)

			return
		}
	}
}

func isBlank(node *html.Node) bool { return strings.TrimSpace(textOf(node)) == "" }

// removeBlank removes an element with no words, and leaves the anchors inside it.
func removeBlank(node *html.Node) {
	for _, child := range slices.Collect(node.ChildNodes()) {
		if child.DataAtom != atom.Span {
			node.RemoveChild(child)
		}
	}

	unwrap(node)
}

// unwrap puts what is inside an element in its place, after an anchor with the element's ID.
func unwrap(node *html.Node) {
	parent := node.Parent
	if id := cmp.Or(LookupAttribute(node, "id"), LookupAttribute(node, "name")); id != "" {
		anchor := &html.Node{Type: html.ElementNode, Data: "span", DataAtom: atom.Span}
		anchor.Attr = []html.Attribute{{Key: "id", Val: id}}
		parent.InsertBefore(anchor, node)
	}

	for _, child := range slices.Collect(node.ChildNodes()) {
		node.RemoveChild(child)
		parent.InsertBefore(child, node)
	}

	parent.RemoveChild(node)
}

// arrangeSections leaves out the sections that PMT's page shows itself or cannot follow, and moves
// those that are no part of the subject to the end.
func arrangeSections(root *html.Node) {
	leftOut := []string{
		"see also", "references", "external links", "further reading", "contents", "table of contents",
	}
	atEnd := []string{"scripting tools"}

	// takenLevel is the level of the section being taken out, and 0 between two such.
	var moved []*html.Node
	takenLevel, isMoved := 0, false
	for _, node := range slices.Collect(root.ChildNodes()) {
		if headingLevel := levelOf(node); headingLevel > 0 && (takenLevel == 0 || headingLevel <= takenLevel) {
			title := strings.ToLower(strings.TrimSpace(textOf(node)))
			isMoved, takenLevel = slices.Contains(atEnd, title), 0
			if isMoved || slices.Contains(leftOut, title) {
				takenLevel = headingLevel
			}
		}

		if takenLevel == 0 {
			continue
		}

		root.RemoveChild(node)
		if isMoved {
			moved = append(moved, node)
		}
	}

	for _, node := range moved {
		root.AppendChild(node)
	}
}

// resolveLinks makes each link whole, and puts the words of one that leads nowhere in its place. It
// returns the IDs that links of the article lead to.
func resolveLinks(root *html.Node, address *url.URL, options ArticleOptions) map[string]bool {
	ids, targets := map[string]bool{}, map[string]bool{}
	for node := range root.Descendants() {
		if id := LookupAttribute(node, "id"); id != "" {
			ids[id] = true
		}
	}

	for _, node := range slices.Collect(root.Descendants()) {
		if node.DataAtom != atom.A {
			continue
		}

		var attributes []html.Attribute
		target := LookupAttribute(node, "href")
		if place, isInside := strings.CutPrefix(target, "#"); !isInside {
			attributes = resolveOutsideLink(node, target, address, options)
		} else if decoded, err := url.PathUnescape(place); err == nil && ids[decoded] {
			targets[decoded] = true
			attributes = []html.Attribute{{Key: "href", Val: "#" + options.IDPrefix + decoded}}
		}

		if attributes == nil || isBlank(node) {
			unwrap(node)

			continue
		}

		// finish takes the ID away again where nothing leads to it.
		attributes = append(attributes, html.Attribute{Key: "id", Val: LookupAttribute(node, "id")})
		node.Attr = attributes
	}

	return targets
}

// resolveOutsideLink returns the attributes of a link that leads out of the article, or nil where
// it leads nowhere: to no address of the web, or to a page of the wiki that nobody has written.
func resolveOutsideLink(link *html.Node, target string, from *url.URL, options ArticleOptions) []html.Attribute {
	address, err := from.Parse(target)
	if err != nil || target == "" || (address.Scheme != "https" && address.Scheme != "http") {
		return nil
	}

	isUnwritten := slices.Contains(strings.Fields(LookupAttribute(link, "class")), "new")
	if isUnwritten || address.Query().Has("redlink") {
		return nil
	}

	attributes := []html.Attribute{{Key: "href", Val: address.String()}}
	if options.Opens != nil {
		if opens := options.Opens(address); opens != "" {
			attributes = append(attributes, html.Attribute{Key: "data-opens", Val: opens})
		}
	}

	return attributes
}

// fillHeadings gives each heading its level, and an ID where it has none, and returns them all.
func fillHeadings(root *html.Node, options ArticleOptions) []Heading {
	const lowestLevel = 6 // HTML has no h7

	var nodes []*html.Node
	highestLevel := lowestLevel
	for node := range root.Descendants() {
		if headingLevel := levelOf(node); headingLevel > 0 {
			nodes = append(nodes, node)
			highestLevel = min(highestLevel, headingLevel)
		}
	}

	headings := make([]Heading, len(nodes))
	for position, node := range nodes {
		headingLevel := levelOf(node)
		if options.TopHeadingLevel > 0 {
			headingLevel = min(headingLevel-highestLevel+options.TopHeadingLevel, lowestLevel)
		}
		node.Data = "h" + strconv.Itoa(headingLevel)
		node.DataAtom = atom.Lookup([]byte(node.Data))

		id := cmp.Or(LookupAttribute(node, "id"), "section-"+strconv.Itoa(position+1))
		node.Attr = []html.Attribute{{Key: "id", Val: id}}
		headings[position] = Heading{ID: options.IDPrefix + id, Title: describe(node)}
	}

	return headings
}

// finish folds the long tables and leaves each element only the attributes an article has: the ID
// of a heading and of what a link leads to, and the numbers of a table and a list.
func finish(root *html.Node, targets map[string]bool, idPrefix string) {
	numbers := []string{"colspan", "rowspan", "start"}

	for _, node := range slices.Collect(root.Descendants()) {
		if node.Type != html.ElementNode {
			continue
		}

		id := LookupAttribute(node, "id")
		hasID := levelOf(node) > 0 || targets[id]
		if node.DataAtom == atom.Span && !hasID {
			node.Parent.RemoveChild(node)

			continue
		}

		node.Attr = slices.DeleteFunc(node.Attr, func(attribute html.Attribute) bool {
			if node.DataAtom == atom.A {
				return attribute.Key == "id" // resolveLinks gave it the rest
			}
			_, err := strconv.Atoi(attribute.Val)

			return err != nil || !slices.Contains(numbers, attribute.Key)
		})
		if hasID {
			node.Attr = append(node.Attr, html.Attribute{Key: "id", Val: idPrefix + id})
		}
		if node.DataAtom == atom.Table {
			foldTable(node)
		}
	}
}

// foldTable puts a table of more than two rows in a closed fold, which reads the table's caption
// and how many rows it has.
func foldTable(node *html.Node) {
	const openRows = 2

	rowCount := 0
	var caption *html.Node
	for inner := range node.Descendants() {
		switch inner.DataAtom {
		case atom.Tr:
			rowCount++
		case atom.Caption:
			caption = cmp.Or(caption, inner)
		}
	}
	if rowCount <= openRows {
		return
	}

	title := "Table"
	if caption != nil {
		title = cmp.Or(describe(caption), title)
		caption.Parent.RemoveChild(caption)
	}

	fold := &html.Node{Type: html.ElementNode, Data: "details", DataAtom: atom.Details}
	summary := &html.Node{Type: html.ElementNode, Data: "summary", DataAtom: atom.Summary}
	summary.AppendChild(&html.Node{Type: html.TextNode, Data: fmt.Sprintf("%s, %d rows", title, rowCount)})

	node.Parent.InsertBefore(fold, node)
	node.Parent.RemoveChild(node)
	fold.AppendChild(summary)
	fold.AppendChild(node)
}

// writeText writes the words inside a node, each block's on lines of their own.
func writeText(words *strings.Builder, node *html.Node) {
	if node.Type == html.TextNode {
		words.WriteString(node.Data)
	}
	for child := range node.ChildNodes() {
		writeText(words, child)
	}

	isBlock := elementRules[node.DataAtom] == keepBlock || levelOf(node) > 0
	if isBlock && !strings.HasSuffix(words.String(), "\n") {
		words.WriteByte('\n')
	}
}

// levelOf returns the level of a heading, and 0 for any other node.
func levelOf(node *html.Node) int {
	if elementRules[node.DataAtom] != keepHeading {
		return 0
	}

	return int(node.Data[1] - '0')
}

// LookupAttribute returns the value of a node's attribute, or "".
func LookupAttribute(node *html.Node, key string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == key {
			return attribute.Val
		}
	}

	return ""
}

// describe returns the words inside a node on one line.
func describe(node *html.Node) string { return strings.Join(strings.Fields(textOf(node)), " ") }

// textOf returns the text inside a node as it is written.
func textOf(node *html.Node) string {
	var text strings.Builder
	for descendant := range node.Descendants() {
		if descendant.Type == html.TextNode {
			text.WriteString(descendant.Data)
		}
	}

	return text.String()
}

// markdown reads Markdown as GitHub does, with the HTML written in it, which ParseHTML then cuts
// down. Each heading gets an ID from its words, so that a link inside the text finds it.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(goldmarkhtml.WithUnsafe()),
)

// ParseMarkdown returns the article of a Markdown text.
func ParseMarkdown(text string, options ArticleOptions) (Article, error) {
	var written bytes.Buffer
	if err := markdown.Convert([]byte(text), &written); err != nil {
		return Article{}, err
	}

	return ParseHTML(written.String(), options)
}
