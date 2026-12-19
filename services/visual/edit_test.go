package visual

import (
	"strings"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
)

// editedCoat is the file that the edits are made in. The coat's layers are its pattern, its emblem
// and its sub.
const editedCoat = "x = {\n" + editedPattern + editedEmblem + editedSub + "}\n"

const (
	editedPattern = "\tpattern = \"pattern_bend.dds\"\n\tcolor1 = hsv { 0 1 1 }\n"
	editedEmblem  = "\tcolored_emblem = {\n\t\ttexture = \"lion.dds\"\n\t\tinstance = { position = { 0.5 0.5 } }\n\t}\n"
	editedSub     = "\tsub = { parent = crown }\n"
)

func TestService_AddLayer(t *testing.T) {
	const textured = "textured_emblem"
	tests := []struct {
		name    string
		role    LayerRole
		after   func(coat Coat) *document.Site
		want    string
		wantErr bool
	}{
		{
			name: "first", role: textured, after: func(Coat) *document.Site { return nil },
			want: "x = {\n\ttextured_emblem = {\n\t\ttexture = \"shield.dds\"\n" +
				"\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n\t}\n" + editedPattern + editedEmblem + editedSub + "}\n",
		},
		{
			name: "after_another", role: RoleSub, after: func(coat Coat) *document.Site { return &coat.Layers[2].Site },
			want: "x = {\n" + editedPattern + editedEmblem + editedSub +
				"\tsub = {\n\t\tparent = \"crown\"\n\t\tinstance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } }\n\t}\n}\n",
		},
		{name: "second_pattern", role: RolePattern, after: func(Coat) *document.Site { return nil }, wantErr: true},
		{
			name: "after_a_parent_s", role: textured,
			after:   func(coat Coat) *document.Site { return &coat.Layers[2].Coat.Layers[0].Site },
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
				return service.AddLayer(coat.Site, test.role, test.after(coat))
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("AddLayer() = %v, want error presence = %t, and leaves\n%s, want\n%s", err, test.wantErr, got, test.want)
			}
		})
	}
}

func TestService_AddLayerToAlias(t *testing.T) {
	service, _, modFolder := makeService(t, nil, map[string]string{coatPath: "x = crown"})
	coat, err := service.ResolveCoat(files.Join(modFolder, coatPath), 1, nil)
	if err != nil {
		t.Fatalf("ResolveCoat() returned an error: %v", err)
	}

	if edit, err := service.AddLayer(coat.Site, RoleSub, nil); err == nil {
		t.Errorf("AddLayer() to a coat written as another's key = %+v, want an error", edit)
	}
}

func TestService_MoveLayer(t *testing.T) {
	got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
		return service.MoveLayer(coat.Layers[2].Site, coat.Layers[1].Site)
	})
	if want := "x = {\n" + editedPattern + editedSub + editedEmblem + "}\n"; err != nil || got != want {
		t.Errorf("MoveLayer() = %v and leaves\n%s, want\n%s", err, got, want)
	}
}

func TestService_AddInstances(t *testing.T) {
	got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
		return service.AddInstances([]document.Site{coat.Layers[1].Site, coat.Layers[2].Site})
	})
	want := strings.NewReplacer(
		"0.5 } }\n", "0.5 } }\n\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n",
		"crown }", "crown instance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } } }",
	).Replace(editedCoat)
	if err != nil || got != want {
		t.Errorf("AddInstances() = %v and leaves\n%s, want\n%s", err, got, want)
	}

	if _, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
		return service.AddInstances([]document.Site{coat.Layers[0].Site})
	}); err == nil {
		t.Error("AddInstances() to the pattern returned no error, want one")
	}
}

func TestService_SetProperties(t *testing.T) {
	rotation := 45.0
	tests := []struct {
		name           string
		listProperties func(coat Coat) []Property
		old, new       string
	}{
		{
			name: "of_the_coat",
			listProperties: func(coat Coat) []Property {
				site := coat.Layers[0].BlockSite

				return []Property{
					{Site: site, Key: string(RolePattern), Text: "pattern_solid.dds"},
					{Site: site, Key: "color1", Color: &jomini.Color{B: 1, A: 1}},
					{Site: site, Key: "color2", Color: &jomini.Color{R: 1, G: 0.5, A: 1}},
					{Site: site, Key: "color4"},
				}
			},
			old: "bend.dds\"\n\tcolor1 = hsv { 0 1 1 }\n",
			new: "solid.dds\"\n\tcolor1 = hsv { 0.67 1 1 }\n\tcolor2 = rgb { 255 128 0 }\n",
		},
		{
			name: "of_an_instance_and_its_layer",
			listProperties: func(coat Coat) []Property {
				instance := *coat.Layers[1].Instances[0].Site

				return []Property{
					{Site: instance, Key: "position", Numbers: []float64{0.1 + 0.2, 0.75}},
					{Site: instance, Key: "rotation", Number: &rotation},
					{Site: coat.Layers[1].BlockSite, Key: "mask", Numbers: []float64{1}},
				}
			},
			old: "\t\tinstance = { position = { 0.5 0.5 } }",
			new: "\t\tmask = { 1 }\n\t\tinstance = { position = { 0.3 0.75 } rotation = 45 }",
		},
		{
			name:           "taken_out",
			listProperties: func(coat Coat) []Property { return []Property{{Site: coat.Site, Key: "color1"}} },
			old:            "\tcolor1 = hsv { 0 1 1 }\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
				return service.SetProperties(test.listProperties(coat))
			})
			if want := strings.Replace(editedCoat, test.old, test.new, 1); err != nil || got != want {
				t.Errorf("SetProperties() = %v and leaves\n%s, want\n%s", err, got, want)
			}
		})
	}
}

func TestService_RemoveBlocks(t *testing.T) {
	tests := []struct {
		name      string
		listSites func(coat Coat) []document.Site
		want      string
		wantErr   bool
	}{
		{
			name: "layer_and_its_instance",
			listSites: func(coat Coat) []document.Site {
				return []document.Site{*coat.Layers[1].Instances[0].Site, coat.Layers[1].Site}
			},
			want: "x = {\n" + editedPattern + editedSub + "}\n",
		},
		{name: "coat", listSites: func(coat Coat) []document.Site { return []document.Site{coat.Site} }},
		{
			name: "site_of_another_text",
			listSites: func(coat Coat) []document.Site {
				coat.Site.Range.EndLine++

				return []document.Site{coat.Site}
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
				return service.RemoveBlocks(test.listSites(coat))
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("RemoveBlocks() = %v, want error presence = %t, and leaves\n%s, want\n%s", err, test.wantErr, got, test.want)
			}
		})
	}
}

func TestService_PasteCoat(t *testing.T) {
	const want = "x = {\n\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n}\n"
	tests := []struct {
		script  string
		want    string
		wantErr bool
	}{
		{script: "coa_copied={\n  pattern=\"a.dds\"\n  colored_emblem={\n  texture=\"b.dds\"\n  }\n}", want: want},
		{script: "pattern=\"a.dds\"\ncolored_emblem={\ntexture=\"b.dds\"\n}", want: want},
		{script: "a text that was copied", wantErr: true},
		{script: `{ pattern = "a.dds"`, wantErr: true},
	}

	for _, test := range tests {
		got, err := editCoat(t, func(service *Service, coat Coat) (loadorder.FileEdit, error) {
			return service.PasteCoat(coat.Site, test.script)
		})
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("PasteCoat(%q) = %v, want error presence = %t, and leaves\n%s, want\n%s",
				test.script, err, test.wantErr, got, test.want)
		}
	}
}

func TestService_CreateCoat(t *testing.T) {
	service, _, modFolder := makeService(t, nil, nil)

	tests := []struct {
		modID   string
		name    string
		script  string
		want    string
		wantErr bool
	}{
		{
			modID: modID, name: "House Ærn's Arms",
			want: "house_rn_s_arms = {\n\tpattern = \"pattern_solid.dds\"\n\tcolor1 = \"white\"\n\tcolor2 = \"black\"\n}\n",
		},
		{
			modID: modID, name: "pasted", script: "\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n",
			want: "pasted = {\n\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n}\n",
		},
		{modID: modID, name: "bad", script: "no coat", wantErr: true},
		{modID: modID, name: "!", wantErr: true},
		{modID: "gone", name: "arms", wantErr: true},
	}

	for _, test := range tests {
		edit, err := service.CreateCoat(test.modID, test.name, test.script)
		if (err != nil) != test.wantErr {
			t.Errorf("CreateCoat(%q, %q, %q) returned the error %v, want error presence = %t",
				test.modID, test.name, test.script, err, test.wantErr)
		}
		if err != nil {
			continue
		}

		newPath := files.Join(modFolder, "common/coat_of_arms/coat_of_arms/"+files.ToSlug(test.name)+".txt")
		if got := applyEdit(t, service, edit, newPath); got != test.want {
			t.Errorf("CreateCoat(%q, %q, %q) writes\n%s, want\n%s", test.modID, test.name, test.script, got, test.want)
		}
	}
}

func TestService_CopyCoat(t *testing.T) {
	const gamePath = "common/coat_of_arms/coat_of_arms/01.txt"
	service, gameFolder, modFolder := makeService(t, map[string]string{
		gamePath: "@third = 0.3\n@other = 1\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n",
	}, nil)

	coat, err := service.ResolveCoat(files.Join(gameFolder, gamePath), 1, nil)
	if err != nil {
		t.Fatalf("ResolveCoat() returned an error: %v", err)
	}

	edit, err := service.CopyCoat(coat.Site, modID)
	if err != nil {
		t.Fatalf("CopyCoat() returned an error: %v", err)
	}

	newPath := files.Join(modFolder, "common/coat_of_arms/coat_of_arms/k_sweden.txt")
	want := "@third = 0.3\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n"
	if got := applyEdit(t, service, edit, newPath); got != want {
		t.Errorf("CopyCoat() writes\n%s, want\n%s", got, want)
	}
}

// editCoat returns the text that an edit of editedCoat leaves, or the error of making the edit.
// The call that makes it is given the coat as it is resolved.
func editCoat(t *testing.T, edit func(service *Service, coat Coat) (loadorder.FileEdit, error)) (string, error) {
	t.Helper()

	service, _, modFolder := makeService(t, nil, map[string]string{coatPath: editedCoat})
	path := files.Join(modFolder, coatPath)
	coat, err := service.ResolveCoat(path, 1, nil)
	if err != nil {
		t.Fatalf("resolve the coat to edit: %v", err)
	}

	fileEdit, err := edit(service, coat)
	if err != nil {
		return "", err
	}

	return applyEdit(t, service, fileEdit, path), nil
}

// applyEdit applies an edit as the frontend does, and returns the text of a file after it.
func applyEdit(t *testing.T, service *Service, fileEdit loadorder.FileEdit, path string) string {
	t.Helper()

	if _, err := service.workspace.ApplyEdit(fileEdit); err != nil {
		t.Fatalf("apply the edit: %v", err)
	}

	text, err := files.ReadText(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return text.Text
}
