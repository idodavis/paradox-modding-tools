package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/install"
)

func TestOpenConfig(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Config
		wantErr bool
	}{
		{
			name:    "an_install",
			content: `{"installs":[{"id":"a","game":"ck3","folder":"C:/CK3"}]}`,
			want:    Config{Installs: []Install{{ID: "a", Game: install.CK3, Folder: "C:/CK3"}}},
		},
		{name: "cut_off", content: `{"installs":[{"id":"a"`, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeConfig(t, test.content)
			service := NewService(OpenConfig(application.New(application.Options{}), path), nil)

			if err := service.VerifyConfig(); (err != nil) != test.wantErr {
				t.Errorf("VerifyConfig() = %v, want error presence = %t", err, test.wantErr)
			}
			if diff := cmp.Diff(test.want, *service.config.Config(), cmpopts.IgnoreUnexported(install.Version{})); diff != "" {
				t.Errorf("Config() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestReadSetting(t *testing.T) {
	const key = "agents.port"
	tests := []struct {
		settings map[string]any
		want     int
	}{
		{want: 1},
		{settings: map[string]any{key: 2}, want: 2},
		{settings: map[string]any{key: float64(3)}, want: 3},
		{settings: map[string]any{key: "four"}, want: 1},
	}

	for _, test := range tests {
		if got := ReadSetting(test.settings, key, 1); got != test.want {
			t.Errorf("ReadSetting(%v, %q, 1) = %d, want %d", test.settings, key, got, test.want)
		}
	}

	settings := map[string]any{key: []any{"git", "npm"}}
	if got, want := ReadSetting[[]string](settings, key, nil), []string{"git", "npm"}; !slices.Equal(got, want) {
		t.Errorf("ReadSetting(%v, %q, nil) = %q, want %q", settings, key, got, want)
	}
}

func TestConfigFile_Edit(t *testing.T) {
	app := application.New(application.Options{})
	sections := make(chan any, 1)
	t.Cleanup(app.Event.On(EventConfigChanged, func(event *application.CustomEvent) { sections <- event.Data }))

	path := filepath.Join(t.TempDir(), "pmt", "config.json")
	config := OpenConfig(app, path)
	err := config.Edit(SectionWorkspaces, func(config *Config) error {
		config.Workspaces = []Workspace{{ID: "a", Name: "My mods", Mods: []Mod{{ID: "b", Color: "o1"}}}}

		return nil
	})
	if err != nil {
		t.Fatalf("Edit() returned an error: %v", err)
	}

	if section := <-sections; section != SectionWorkspaces {
		t.Errorf("EventConfigChanged carried %v, want %v", section, SectionWorkspaces)
	}

	got := OpenConfig(app, path).Config()
	if diff := cmp.Diff(config.Config(), got, cmpopts.IgnoreUnexported(install.Version{})); diff != "" {
		t.Errorf("the config read again differs from the one kept (-kept +read):\n%s", diff)
	}
}

func TestConfigFile_EditError(t *testing.T) {
	const content = `{"workspaces":[{"id":"a","mods":[{"id":"b","color":"o1"}]}]}`
	path := writeConfig(t, content)
	config := OpenConfig(application.New(application.Options{}), path)

	want := errors.New("no")
	err := config.Edit(SectionWorkspaces, func(config *Config) error {
		config.Workspaces[0].Mods[0].Color = "o2"

		return want
	})
	if !errors.Is(err, want) {
		t.Errorf("Edit() = %v, want %v", err, want)
	}
	if got := config.Config().Workspaces[0].Mods[0].Color; got != "o1" {
		t.Errorf("after an edit that failed, the mod's color = %q, want %q", got, "o1")
	}
	if got, err := os.ReadFile(path); string(got) != content {
		t.Errorf("after an edit that failed, the file holds %q, %v, want %q", got, err, content)
	}
}

func TestConfigFile_EditBrokenFile(t *testing.T) {
	const content = "{"
	path := writeConfig(t, content)
	config := OpenConfig(application.New(application.Options{}), path)

	if err := config.Edit(SectionInstalls, func(*Config) error { return nil }); err == nil {
		t.Error("Edit() of a config that could not be read returned no error")
	}
	if got, err := os.ReadFile(path); string(got) != content {
		t.Errorf("after the edit, the file holds %q, %v, want %q", got, err, content)
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write the config: %v", err)
	}

	return path
}
