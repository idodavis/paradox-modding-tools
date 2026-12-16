package workspace

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
)

func TestService_AddMods(t *testing.T) {
	service := makeService(t, nil, map[string]string{traitsPath: "calm = { }\n"})
	first := openWorkspace(t, service).Mods[0]
	modsFolder := filepath.Dir(first.Folder)
	onDisk := filepath.Join(modsFolder, "other")
	writeFile(t, onDisk, "descriptor.mod", "name=\"Other\"\ndependencies={ \"The first mod\" \"Gone\" }\n")
	writeFile(t, onDisk, traitsPath, "cold = { }\n")

	tests := []struct {
		name    string
		added   []AddedMod
		want    []string
		wantErr bool
	}{
		{name: "mod_it_has", added: []AddedMod{{Folder: first.Folder}}, want: []string{"The first mod"}, wantErr: true},
		{
			name: "second_is_no_mod", added: []AddedMod{{Folder: onDisk}, {Folder: t.TempDir()}},
			want: []string{"The first mod"}, wantErr: true,
		},
		{
			name: "on_disk_and_new",
			added: []AddedMod{
				{Folder: onDisk, IsExternal: true},
				{New: &install.NewModOptions{Name: "Feast", ParentFolder: modsFolder}},
			},
			want: []string{"The first mod", "Other", "Feast"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := service.AddMods(workspaceID, test.added); (err != nil) != test.wantErr {
				t.Fatalf("AddMods() error = %v, want error presence = %t", err, test.wantErr)
			}

			var got []string
			for _, mod := range service.FindOpenWorkspace().Mods {
				got = append(got, mod.Name)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("after AddMods() the mods are %q, want %q", got, test.want)
			}
		})
	}

	open := service.FindOpenWorkspace()
	if got := listTraits(open); !slices.Equal(got, []string{"calm", "cold"}) {
		t.Errorf("after AddMods() the traits are %q, want calm and cold", got)
	}

	other := open.Mods[1]
	if !other.IsExternal || other.Color != "o2" ||
		!slices.Equal(other.Dependencies, []string{firstMod}) || !slices.Equal(other.MissingDependencies, []string{"Gone"}) {
		t.Errorf("the added mod is %+v, want it external, colored o2, needing the first mod and missing Gone", other)
	}
}

func TestService_SaveMods(t *testing.T) {
	service := makeService(t, nil,
		map[string]string{traitsPath: "calm = { }\n"}, map[string]string{traitsPath: "calm = { }\n"})
	open := openWorkspace(t, service)
	first, last := open.Mods[0].Mod, open.Mods[1].Mod
	noColor, unknown, gone := last, last, last
	noColor.Color, unknown.ID, gone.Folder = "", "unknown", filepath.Join(last.Folder, "gone")

	tests := []struct {
		name       string
		mods       []app.Mod
		wantWinner string
		wantErr    bool
	}{
		{name: "named_twice", mods: []app.Mod{first, first}, wantErr: true},
		{name: "unknown_mod", mods: []app.Mod{first, unknown}, wantErr: true},
		{name: "folder_without_a_mod", mods: []app.Mod{first, gone}, wantErr: true},
		{name: "same_order", mods: []app.Mod{first, last}, wantWinner: lastMod},
		{name: "other_order", mods: []app.Mod{noColor, first}, wantWinner: firstMod},
		{name: "one_taken_out", mods: []app.Mod{noColor}, wantWinner: lastMod},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := service.SaveMods(workspaceID, test.mods); (err != nil) != test.wantErr {
				t.Fatalf("SaveMods() error = %v, want error presence = %t", err, test.wantErr)
			}
			if test.wantErr {
				return
			}

			open := service.FindOpenWorkspace()
			definition, ok := open.LoadOrder.Lookup("traits", "calm", "")
			if !ok || definition.Copies[0].Origin != test.wantWinner || len(open.Mods) != len(test.mods) {
				t.Errorf("after SaveMods() calm is %+v in %d mods, want the copy of %q", definition, len(open.Mods), test.wantWinner)
			}
			if color := open.Mods[0].Color; color == "" {
				t.Error("after SaveMods() a mod has no color, want one")
			}
		})
	}

	if !files.IsFolder(first.Folder) {
		t.Errorf("a mod taken out of the workspace lost its folder %s", first.Folder)
	}
}

func TestService_SaveDescriptor(t *testing.T) {
	service := makeService(t, nil, nil)
	mod := openWorkspace(t, service).Mods[0]
	before := readFile(t, mod.DescriptorPath)

	descriptor := mod.Descriptor
	descriptor.Name = "Feasts"
	undo, err := service.SaveDescriptor(mod.ID, descriptor)
	if err != nil {
		t.Fatalf("SaveDescriptor() returned an error: %v", err)
	}

	want := strings.Replace(before, "The first mod", "Feasts", 1)
	if got := readFile(t, mod.DescriptorPath); got != want {
		t.Errorf("SaveDescriptor() wrote %q, want %q", got, want)
	}
	if got := service.FindOpenWorkspace().Mods[0].Name; got != "Feasts" {
		t.Errorf("after SaveDescriptor() the mod is %q, want Feasts", got)
	}

	if _, err := service.ApplyEdit(undo); err != nil {
		t.Fatalf("ApplyEdit() of the undo returned an error: %v", err)
	}
	if got := readFile(t, mod.DescriptorPath); got != before {
		t.Errorf("the undo of SaveDescriptor() left %q, want %q", got, before)
	}
}

func TestPickColors(t *testing.T) {
	tests := []struct {
		colors []string
		want   []string
	}{
		{colors: []string{"", "o1", ""}, want: []string{"o2", "o1", "o3"}},
		{colors: []string{"#ff0000", ""}, want: []string{"#ff0000", "o1"}},
	}

	// One more mod than there are colors.
	var all, allWant []string
	for number := range 17 {
		all = append(all, "")
		allWant = append(allWant, fmt.Sprintf("o%d", number%16+1))
	}
	tests = append(tests, struct{ colors, want []string }{colors: all, want: allWant})

	for _, test := range tests {
		mods := make([]app.Mod, len(test.colors))
		for position, color := range test.colors {
			mods[position].Color = color
		}

		pickColors(mods)
		got := make([]string, len(mods))
		for position, mod := range mods {
			got[position] = mod.Color
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("pickColors(%q) = %q, want %q", test.colors, got, test.want)
		}
	}
}
