package markup

import "testing"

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
