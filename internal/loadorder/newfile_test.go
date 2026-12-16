package loadorder

import (
	"path/filepath"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
)

func TestLoadOrder_BuildNewPath(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{
		"common/traits/00_traits.txt": "brave = { }\n",
		"events/feast.txt":            "namespace = feast\nfeast.1 = { }\n",
		"gfx/models/cup.asset":        "pdxmesh = { }\n",
		"gfx/models/new_file.asset":   "pdxmesh = { }\n",
		"gfx/models/notes.txt":        "cup = { }\n",
	}, map[string]string{"descriptor.mod": ""})
	folder := l.Mounts.Roots[1].Folder

	// The folder's name is the test's own, and all digits.
	name := filepath.Base(folder)
	writeFile(t, folder, "common/traits/"+name+"_traits.txt", "")
	writeFile(t, folder, "common/traits/"+name+"_traits_2.txt", "")
	writeFile(t, folder, "localization/french/"+name+"_l_french.yml", "")

	tests := []struct {
		folder string
		want   string
	}{
		{folder: "events", want: name + "_events.txt"},
		{folder: "events/feasts", want: name + "_events.txt"},
		{folder: "common/traits", want: name + "_traits_3.txt"},
		{folder: "localization/english", want: name + "_l_english.yml"},
		{folder: "localization/french", want: name + "_2_l_french.yml"},
		{folder: "localization/replace", want: name + "_l_english.yml"},
		{folder: "gfx/models/cups", want: "new_file.asset"},
		{folder: "notes", want: "new_file.txt"},
		{folder: "", want: "new_file.txt"},
	}

	for _, test := range tests {
		newFolder := files.Join(folder, test.folder)
		if got := l.BuildNewPath(newFolder); got != filepath.Join(newFolder, test.want) {
			t.Errorf("BuildNewPath(%q) = %q, want the name %q", test.folder, got, test.want)
		}
	}
}

func TestLoadOrder_BuildNewText(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{
		"common/traits/00_traits.txt": "brave = { }\n",
		"events/feast.txt":            "namespace = feast\nfeast.1 = { }\n",
	}, map[string]string{"descriptor.mod": ""})
	folder := l.Mounts.Roots[1].Folder

	tests := []struct {
		relativePath string
		want         string
	}{
		{relativePath: "events/feasts/feast.txt", want: "namespace = " + filepath.Base(folder) + "\n\n"},
		{relativePath: "events/notes.md"},
		{relativePath: "common/traits/traits.txt"},
		{relativePath: "localization/german/feast_l_french.yml", want: "l_french:\n"},
		{relativePath: "localization/german/feast.yml", want: "l_german:\n"},
	}

	for _, test := range tests {
		want := files.NewText(test.relativePath, test.want)
		if got := l.BuildNewText(files.Join(folder, test.relativePath)); got != want {
			t.Errorf("BuildNewText(%q) = %+v, want %+v", test.relativePath, got, want)
		}
	}
}
