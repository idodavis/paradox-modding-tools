package install

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	scriptPath   = "descriptor.mod"
	metadataPath = "metadata.json"
)

func TestDependency_IsOn(t *testing.T) {
	tests := []struct {
		dependency Dependency
		descriptor Descriptor
		want       bool
	}{
		{dependency: Dependency{ID: "a", Name: "Base"}, descriptor: Descriptor{ID: "a", Name: "Base mod"}, want: true},
		{dependency: Dependency{Name: "Base"}, descriptor: Descriptor{Name: "Base"}, want: true},
		{dependency: Dependency{ID: "a"}, descriptor: Descriptor{ID: "b"}},
		{dependency: Dependency{}, descriptor: Descriptor{}},
	}

	for _, test := range tests {
		if got := test.dependency.IsOn(test.descriptor); got != test.want {
			t.Errorf("%+v.IsOn(%+v) = %t, want %t", test.dependency, test.descriptor, got, test.want)
		}
	}
}

func TestParseDescriptor(t *testing.T) {
	tests := []struct {
		name string
		path string
		text string
		want Descriptor
	}{
		{
			name: "script",
			path: scriptPath,
			text: "version=\"1.0 'Roll of Arms'\"\ntags={\n\t\"Events\"\n\t\"1.21 'Florin'\"\n}\nname=\"A mod\"\n" +
				"picture=\"thumbnail.png\"\nreplace_path=\"events\"\nreplace_path=\"common/traits\"\n" +
				"supported_version=\"1.21.*\"\nremote_file_id=\"22\"\ndependencies={ \"Base\" }",
			want: Descriptor{
				Name: "A mod", Version: "1.0 'Roll of Arms'", GameVersion: ParseVersion("1.21.*"),
				Tags: []string{"Events", "1.21 'Florin'"}, Thumbnail: "thumbnail.png", WorkshopID: "22",
				ReplacePaths: []string{"events", "common/traits"}, Dependencies: []Dependency{{Name: "Base"}},
			},
		},
		{
			name: "metadata",
			path: metadataPath,
			text: `{"name": "A mod", "id": "a.mod", "version": "1.1", "supported_game_version": "1.4.*",
				"short_description": "Short", "tags": ["Map"], "picture": null,
				"relationships": [
					{"rel_type": "dependency", "id": "base", "display_name": "Base", "resource_type": "mod"},
					{"rel_type": "dependency", "id": "dlc", "display_name": "A DLC", "resource_type": "dlc"},
					{"rel_type": "load_after", "id": "other", "display_name": "Other", "resource_type": "mod"}
				],
				"game_custom_data": {"replace_paths": ["events"]}}`,
			want: Descriptor{
				ID: "a.mod", Name: "A mod", Version: "1.1", GameVersion: ParseVersion("1.4.*"), Description: "Short",
				Tags: []string{"Map"}, ReplacePaths: []string{"events"}, Dependencies: []Dependency{{ID: "base", Name: "Base"}},
			},
		},
		{name: "empty_script", path: scriptPath},
		{name: "empty_metadata", path: metadataPath, text: "{}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseDescriptor(test.path, test.text)
			if err != nil {
				t.Fatalf("ParseDescriptor(%q) returned an error: %v", test.path, err)
			}
			if diff := cmp.Diff(test.want, got, cmp.Comparer(isSameVersion)); diff != "" {
				t.Errorf("ParseDescriptor(%q) (-want +got):\n%s", test.path, diff)
			}
		})
	}
}

func TestParseDescriptorBroken(t *testing.T) {
	if _, err := ParseDescriptor(metadataPath, `{"name": "A mod",`); err == nil {
		t.Error("ParseDescriptor() of JSON cut short returned no error")
	}
}

func TestEditDescriptor(t *testing.T) {
	const script = "version=\"1.0\"\r\ntags={\r\n\t\"Map\"\r\n}\r\nname=\"A mod\" # mine\r\nunknown=yes"
	const metadata = "{\n  \"version\" : \"1.0\",\n  \"other\" : [1, 2],\n  \"name\" : \"A mod\",\n  \"tags\" : [ ]\n}\n"

	tests := []struct {
		name       string
		path       string
		text       string
		descriptor Descriptor
		want       string
	}{
		{
			name: "script_same", path: scriptPath, text: script,
			descriptor: Descriptor{Name: "A mod", Version: "1.0", Tags: []string{"Map"}}, want: script,
		},
		{
			name: "script", path: scriptPath, text: script,
			descriptor: Descriptor{
				Name: "B & C", Version: "1.0", Tags: []string{"Map", "Events"}, GameVersion: ParseVersion("1.21.*"), WorkshopID: "22",
			},
			want: "version=\"1.0\"\r\ntags={\r\n\t\"Map\"\r\n\t\"Events\"\r\n}\r\nname=\"B & C\" # mine\r\nunknown=yes\r\n" +
				"supported_version=\"1.21.*\"\r\nremote_file_id=\"22\"\r\n",
		},
		{
			name: "script_removed", path: scriptPath, text: "name=\"A mod\"\npicture=\"a.png\"\ntags={\n\t\"Map\"\n}\n",
			descriptor: Descriptor{Name: "A mod"}, want: "name=\"A mod\"\n",
		},
		{
			name: "metadata_same", path: metadataPath, text: metadata,
			descriptor: Descriptor{Name: "A mod", Version: "1.0"}, want: metadata,
		},
		{
			name: "metadata", path: metadataPath, text: metadata,
			descriptor: Descriptor{
				Name: "B & C", Version: "1.0", Tags: []string{"Map", "Events"}, Thumbnail: "a.png", GameVersion: ParseVersion("1.4.*"),
			},
			want: "{\n  \"version\" : \"1.0\",\n  \"other\" : [1, 2],\n  \"name\" : \"B & C\",\n  \"tags\" : [\"Map\", \"Events\"],\n" +
				"  \"picture\": \"a.png\",\n  \"supported_game_version\": \"1.4.*\"\n}\n",
		},
		{
			name: "metadata_lines", path: metadataPath, text: "{\n\t\"tags\": [\n\t\t\"Map\"\n\t]\n}",
			descriptor: Descriptor{Tags: []string{"Map", "Events"}}, want: "{\n\t\"tags\": [\n\t\t\"Map\",\n\t\t\"Events\"\n\t]\n}",
		},
		{
			name: "metadata_empty", path: metadataPath, text: "{}",
			descriptor: Descriptor{ID: "a", Name: "A mod"}, want: `{"name": "A mod","id": "a"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			edits, err := EditDescriptor(test.path, test.text, test.descriptor)
			if err != nil {
				t.Fatalf("EditDescriptor(%q) returned an error: %v", test.path, err)
			}

			got, err := edits.Apply(test.text)
			if err != nil {
				t.Fatalf("apply the edits: %v", err)
			}
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("EditDescriptor(%q) (-want +got):\n%s", test.path, diff)
			}
		})
	}
}

func TestEditDescriptorQuoted(t *testing.T) {
	for _, descriptor := range []Descriptor{{Name: `My "mod"`}, {Tags: []string{"a\nb"}}} {
		if _, err := EditDescriptor(scriptPath, "", descriptor); err == nil {
			t.Errorf("EditDescriptor() to %+v returned no error, want one: script cannot hold it", descriptor)
		}
	}
}
