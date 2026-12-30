package patchcenter

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/engine/patch"
)

func TestReadArticles(t *testing.T) {
	source := makeTestArchive(t, map[string]string{
		"1.8/discord.md": "## Table of Contents\n" +
			"* [Effects](changes_script_docs.md#effects)\n" +
			"## Breaking Changes\n" +
			"See [File Changes](changes_files.md) and [Buildings](types/buildings.md).\n\n" +
			"### Subheading\n\n" +
			"**Renamed**\n" +
			"- `old_effect` -> `new_effect`\n",
		"1.8/types_index.md": "",
	})

	articles, renames, err := readArticles(source, "coop/vic3", "1.8", nil)
	if err != nil {
		t.Fatalf("readArticles() error: %v", err)
	}

	if len(articles) != 1 {
		t.Fatalf("readArticles() returned %d articles, want 1", len(articles))
	}

	article := articles[0]
	if !article.Breaking || article.Title != "Breaking Changes" {
		t.Errorf("article = %+v, want Breaking Changes with Breaking=true", article)
	}

	if !strings.Contains(article.HTML, `data-opens="tab:files"`) {
		t.Errorf("article HTML missing tab data-opens: %s", article.HTML)
	}

	if !strings.Contains(article.HTML, "<h3") {
		t.Errorf("article HTML did not shift ### heading to h3: %s", article.HTML)
	}

	wantRenames := []patch.KeyRename{{Key: "old_effect", Replacement: "new_effect"}}
	if !slices.Equal(renames, wantRenames) {
		t.Errorf("renames = %+v, want %+v", renames, wantRenames)
	}
}

func makeTestArchive(t *testing.T, entries map[string]string) archive {
	t.Helper()

	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range entries {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}

		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	reader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}

	out := make(archive, len(reader.File))
	for _, entry := range reader.File {
		out[entry.Name] = entry
	}

	return out
}
