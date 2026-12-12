package files

import "testing"

func TestIsWithin(t *testing.T) {
	tests := []struct {
		folder string
		path   string
		want   bool
	}{
		{folder: `C:\Mods\A`, path: `c:\mods\a`, want: true},
		{folder: `C:\Mods\B`, path: `C:\Mods\B\common\a.txt`, want: true},
		{folder: `C:\Mods\C`, path: `C:\Mods\C2`, want: false},
		{folder: "", path: "", want: false},
	}

	for _, test := range tests {
		if got := IsWithin(test.folder, test.path); got != test.want {
			t.Errorf("IsWithin(%q, %q) = %t, want %t", test.folder, test.path, got, test.want)
		}
	}
}

func TestToRelativePath(t *testing.T) {
	tests := []struct {
		folder string
		path   string
		want   string
		wantOK bool
	}{
		{folder: `C:\Mods\Mod`, path: `c:\mods\mod\events\A.txt`, want: "events/A.txt", wantOK: true},
		{folder: "C:/Mods/Mod", path: `C:\Mods\Mod`},
		{folder: "C:/Mods/Mod", path: `C:\Mods\Mod2\x.txt`},
		{folder: "/home/me/mod/", path: "/home/me/mod/common/x.txt", want: "common/x.txt", wantOK: true},
		{folder: "/home/me/mod", path: "/home/me/mod/../other/x.txt"},
		{folder: `C:\Users\İsmail\mod`, path: `C:\Users\İsmail\mod\common\x.txt`, want: "common/x.txt", wantOK: true},
	}

	for _, test := range tests {
		got, ok := ToRelativePath(test.folder, test.path)
		if got != test.want || ok != test.wantOK {
			t.Errorf("ToRelativePath(%q, %q) = %q, %t, want %q, %t",
				test.folder, test.path, got, ok, test.want, test.wantOK)
		}
		if under := IsUnder(test.folder, test.path); under != test.wantOK {
			t.Errorf("IsUnder(%q, %q) = %t, want %t", test.folder, test.path, under, test.wantOK)
		}
	}
}

func TestFoldPath(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{path: `C:\Mods\My Mod\events\..\common/traits.txt`, want: "c:/mods/my mod/common/traits.txt"},
		{path: "/home/me/Mods/x/", want: "/home/me/mods/x"},
		{path: "C:/MODS/x/./y", want: "c:/mods/x/y"},
	}

	for _, test := range tests {
		if got := FoldPath(test.path); got != test.want {
			t.Errorf("FoldPath(%q) = %q, want %q", test.path, got, test.want)
		}
	}
}

func TestFindNearestFolder(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "logs/old.log")

	tests := []struct {
		path   string
		want   string
		wantOK bool
	}{
		{path: Join(folder, "logs"), want: Join(folder, "logs"), wantOK: true},
		{path: Join(folder, "logs/error.log"), want: Join(folder, "logs"), wantOK: true},
		{path: Join(folder, "logs/old.log"), want: Join(folder, "logs"), wantOK: true},
		{path: Join(folder, "missing/deeper/error.log"), want: folder, wantOK: true},
	}

	for _, test := range tests {
		got, ok := FindNearestFolder(test.path)
		if got != test.want || ok != test.wantOK {
			t.Errorf("FindNearestFolder(%q) = %q, %t, want %q, %t", test.path, got, ok, test.want, test.wantOK)
		}
	}
}

func TestToSlug(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: "  My Great Mod!! v2.0 ", want: "my_great_mod_v2_0"},
		{text: "Crème Brûlée", want: "creme_brulee"},
		{text: "Ünal's Mod", want: "unal_s_mod"},
		{text: "Straße", want: "strae"},
		{text: "___", want: ""},
		{text: "a-b_c d", want: "a_b_c_d"},
	}

	for _, test := range tests {
		if got := ToSlug(test.text); got != test.want {
			t.Errorf("ToSlug(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}
