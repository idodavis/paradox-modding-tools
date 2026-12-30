package markup

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

const wikiPage = "https://eu5.paradoxwikis.com/Event_modding"

func TestParseHTML(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "plain", text: "<p>An <b>event</b>.</p>", want: "<p>An <b>event</b>.</p>"},
		{name: "attributes", text: `<p style="color:red" onclick="run()" data-opens="x">An event.</p>`, want: "<p>An event.</p>"},
		{name: "unknown_element", text: `<div><font color="red">An <u>event</u></font>.</div>`, want: "An event."},
		{name: "script", text: "a<script>run()</script><style>p{}</style><svg><title>b</title></svg><!-- c -->d", want: "ad"},
		{name: "picture", text: `<p><a href="/File:A.png"><img src="a.png"></a></p><p>b</p>`, want: "<p>b</p>"},
		{
			name: "wiki_boxes",
			text: `<div class="eu4box metadata">Verify this.</div><div id="toc" class="toc"><h2>Contents</h2></div>` +
				`<p>An event.<sup class="reference"><a href="#cite_note-1">[1]</a></sup> <a href="#top">[top]</a></p>`,
			want: "<p>An event. </p>",
		},
		{
			name: "wiki_heading",
			text: `<h2><span id="Old.2Fid"></span><span class="mw-headline" id="Trigger">Trigger</span>` +
				`<span class="mw-editsection">[edit]</span></h2>`,
			want: `<h2 id="Trigger">Trigger</h2>`,
		},
		{name: "heading_without_id", text: "<h2>One</h2><h2> </h2><h3>Two</h3>", want: `<h2 id="section-1">One</h2><h3 id="section-2">Two</h3>`},
		{name: "cells", text: `<table><tr><td colspan="2" rowspan="all">a</td></tr></table>`, want: `<table><tbody><tr><td colspan="2">a</td></tr></tbody></table>`},
		{
			name: "long_table",
			text: "<table><caption>The <b>types</b>\n</caption><tr></tr><tr></tr><tr></tr></table>",
			want: "<details><summary>The types, 3 rows</summary><table><tbody><tr></tr><tr></tr><tr></tr></tbody></table></details>",
		},
		{
			name: "long_table_without_caption", text: "<table><tr></tr><tr></tr><tr></tr></table>",
			want: "<details><summary>Table, 3 rows</summary><table><tbody><tr></tr><tr></tr><tr></tr></tbody></table></details>",
		},
		{
			name: "sections",
			text: `<h2>Scripting tools</h2>a<h2>Use</h2>b<h2>References</h2>c<h3>Books</h3>d<h2>More</h2>e`,
			want: `<h2 id="section-1">Use</h2>b<h2 id="section-2">More</h2>e<h2 id="section-3">Scripting tools</h2>a`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			article, err := ParseHTML(test.text, ArticleOptions{Address: wikiPage})
			if err != nil {
				t.Fatalf("ParseHTML(%q) returned an error: %v", test.text, err)
			}
			if article.HTML != test.want {
				t.Errorf("ParseHTML(%q).HTML = %q, want %q", test.text, article.HTML, test.want)
			}
		})
	}
}

func TestParseHTML_Links(t *testing.T) {
	// The wiki's own pages open in the app.
	opens := func(address *url.URL) string {
		if title, ok := strings.CutPrefix(address.Path, "/"); ok && address.Host == "eu5.paradoxwikis.com" {
			return title
		}

		return ""
	}

	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "wiki_page", text: `<a href="/Scope" title="Scope">s</a>`,
			want: `<a href="https://eu5.paradoxwikis.com/Scope" data-opens="Scope">s</a>`,
		},
		{name: "other_site", text: `<a href="https://example.com/a?b=1">s</a>`, want: `<a href="https://example.com/a?b=1">s</a>`},
		{name: "unwritten_page", text: `<a href="/index.php?title=New&amp;action=edit&amp;redlink=1" class="new">s</a>`, want: "s"},
		{name: "no_web_address", text: `<a href="javascript:run()">a</a><a href="steam://run/1">b</a><a>c</a>`, want: "abc"},
		{name: "place", text: `<h2 id="A_b">A b</h2><a href="#A_b">s</a>`, want: `<h2 id="x-A_b">A b</h2><a href="#x-A_b">s</a>`},
		{name: "encoded_place", text: `<h2 id="Größe">G</h2><a href="#Gr%C3%B6%C3%9Fe">s</a>`, want: `<h2 id="x-Größe">G</h2><a href="#x-Größe">s</a>`},
		{name: "missing_place", text: `<a href="#Gone">s</a>`, want: "s"},
		{
			name: "place_in_a_list", text: `<ul><li id="one">a</li><li id="two">b</li></ul><a href="#two">s</a>`,
			want: `<ul><li>a</li><li id="x-two">b</li></ul><a href="#x-two">s</a>`,
		},
		{
			name: "place_in_a_box", text: `<div id="one">a</div><div id="two">b</div><a href="#two">s</a>`,
			want: `a<span id="x-two"></span>b<a href="#x-two">s</a>`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			article, err := ParseHTML(test.text, ArticleOptions{Address: wikiPage, Opens: opens, IDPrefix: "x-"})
			if err != nil {
				t.Fatalf("ParseHTML(%q) returned an error: %v", test.text, err)
			}
			if article.HTML != test.want {
				t.Errorf("ParseHTML(%q).HTML = %q, want %q", test.text, article.HTML, test.want)
			}
		})
	}
}

func TestParseHTML_TooDeep(t *testing.T) {
	if _, err := ParseHTML(strings.Repeat("<b>", 10_000), ArticleOptions{}); err == nil {
		t.Error("ParseHTML of 10,000 nested elements returned no error")
	}
}

func TestParseHTML_Text(t *testing.T) {
	const text = "<h2>Events</h2><ul><li>An <b>eve</b>nt</li><li>one</li></ul><table><tr><td>a</td><td>b</td></tr></table>"

	article, err := ParseHTML(text, ArticleOptions{})
	if err != nil {
		t.Fatalf("ParseHTML(%q) returned an error: %v", text, err)
	}
	if want := "Events\nAn event\none\na\nb"; article.Text != want {
		t.Errorf("ParseHTML(%q).Text = %q, want %q", text, article.Text, want)
	}
}

func TestParseHTML_Headings(t *testing.T) {
	const text = `<h2 id="one">One  <code>a</code></h2><h4 id="two">Two</h4><h3>Three</h3>`

	tests := []struct {
		topHeadingLevel int
		want            []Heading
		wantHTML        string
	}{
		{
			topHeadingLevel: 0,
			want: []Heading{
				{ID: "n-one", Title: "One a"}, {ID: "n-two", Title: "Two"},
				{ID: "n-section-3", Title: "Three"},
			},
			wantHTML: `<h2 id="n-one">One  <code>a</code></h2><h4 id="n-two">Two</h4><h3 id="n-section-3">Three</h3>`,
		},
		{
			topHeadingLevel: 5,
			want: []Heading{
				{ID: "n-one", Title: "One a"}, {ID: "n-two", Title: "Two"},
				{ID: "n-section-3", Title: "Three"},
			},
			wantHTML: `<h5 id="n-one">One  <code>a</code></h5><h6 id="n-two">Two</h6><h6 id="n-section-3">Three</h6>`,
		},
	}
	for _, test := range tests {
		article, err := ParseHTML(text, ArticleOptions{TopHeadingLevel: test.topHeadingLevel, IDPrefix: "n-"})
		if err != nil {
			t.Fatalf("ParseHTML(%q) returned an error: %v", text, err)
		}
		if !slices.Equal(article.Headings, test.want) {
			t.Errorf("at the level %d the headings are %+v, want %+v", test.topHeadingLevel, article.Headings, test.want)
		}
		if article.HTML != test.wantHTML {
			t.Errorf("at the level %d the HTML is %q, want %q", test.topHeadingLevel, article.HTML, test.wantHTML)
		}
	}
}

func TestParseMarkdown(t *testing.T) {
	const notes = "https://github.com/owner/name/blob/HEAD/notes/1.19/readme.md"

	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "heading", text: "# New effects\n\nSee [them](#new-effects).",
			want: "<h3 id=\"new-effects\">New effects</h3>\n<p>See <a href=\"#new-effects\">them</a>.</p>",
		},
		{
			name: "relative_link", text: "[files](./changes_files.md)",
			want: `<p><a href="https://github.com/owner/name/blob/HEAD/notes/1.19/changes_files.md">files</a></p>`,
		},
		{name: "code", text: "```pdx\nadd_gold = { value < 5 }\n```", want: "<pre><code>add_gold = { value &lt; 5 }\n</code></pre>"},
		{name: "removed", text: "~~old~~", want: "<p><del>old</del></p>"},
		{name: "html", text: "Press <kbd>F1</kbd><script>run()</script>.", want: "<p>Press <kbd>F1</kbd>.</p>"},
		{name: "list_from_three", text: "3. c\n4. d", want: "<ol start=\"3\">\n<li>c</li>\n<li>d</li>\n</ol>"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			article, err := ParseMarkdown(test.text, ArticleOptions{Address: notes, TopHeadingLevel: 3})
			if err != nil {
				t.Fatalf("ParseMarkdown(%q) returned an error: %v", test.text, err)
			}
			if article.HTML != test.want {
				t.Errorf("ParseMarkdown(%q).HTML = %q, want %q", test.text, article.HTML, test.want)
			}
		})
	}
}
