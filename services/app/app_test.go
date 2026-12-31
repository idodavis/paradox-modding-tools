package app

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReadJSON(t *testing.T) {
	config, err := ReadJSON[Config](filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || !reflect.DeepEqual(config, Config{}) {
		t.Fatalf("ReadJSON(missing) = %+v, %v, want empty Config", config, err)
	}
}

func TestWriteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	sample := Config{
		Installs: []Install{{ID: "ck3-steam", Game: "ck3", Path: `C:\Games\ck3`, Version: "1.16"}},
		Workspaces: []Workspace{{
			ID:      "w1",
			Name:    "Mine",
			Install: "ck3-steam",
			Mods:    []Mod{{ID: "m1", Folder: `C:\Mods\m1`}},
		}},
		Settings: map[string]string{"appearance.colorMode": "light"},
	}
	if err := WriteJSON(path, sample); err != nil {
		t.Fatal(err)
	}

	config, err := ReadJSON[Config](path)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(config, sample) {
		t.Fatalf("ReadJSON() = %+v, want %+v", config, sample)
	}
}

func TestOpenConfig(t *testing.T) {
	file := openConfig(Folders{App: t.TempDir()})
	if file.readError != nil {
		t.Fatal("a first run gave a read-only config")
	}

	folders := Folders{App: t.TempDir()}
	if err := os.Mkdir(filepath.Join(folders.App, "config.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	file = openConfig(folders)
	if file.readError == nil {
		t.Fatal("an unreadable file gave a writable config")
	}

	if err := file.Update("", func(*Config) error { return nil }); err == nil {
		t.Fatal("a read-only config was written")
	}
}

var createApp = sync.OnceFunc(func() { application.New(application.Options{}) })

func TestUpdateConfig(t *testing.T) {
	createApp()
	file := openConfig(Folders{App: t.TempDir()})
	err := file.Update("workspaces", func(config *Config) error {
		config.Workspaces = append(config.Workspaces, Workspace{ID: "w1", Name: "Mine"})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	config, err := ReadJSON[Config](file.path)
	if err != nil {
		t.Fatal(err)
	}

	if len(config.Workspaces) != 1 || config.Workspaces[0].ID != "w1" {
		t.Fatalf("the file holds %+v after the update", config.Workspaces)
	}

	if snapshot := file.Config(); len(snapshot.Workspaces) != 1 || snapshot.Workspaces[0].ID != "w1" {
		t.Fatalf("the copy holds %+v after the update", snapshot.Workspaces)
	}
}

func TestListSettings(t *testing.T) {
	service := &Service{Config: &ConfigFile{}}
	shapeRegexp := regexp.MustCompile(`^[a-z]+(\.[a-z][A-Za-z0-9]*)+$`)
	keys := map[string]bool{}
	for _, setting := range service.ListSettings() {
		if !shapeRegexp.MatchString(setting.Key) {
			t.Errorf("key %q is not <area>.<noun>", setting.Key)
		}

		if keys[setting.Key] {
			t.Errorf("key %q is listed twice", setting.Key)
		}

		keys[setting.Key] = true
		switch setting.Type {
		case "number", "port":
			if setting.Min >= setting.Max || len(setting.Choices) != 0 {
				t.Errorf("number %q has range %d to %d and %d choices",
					setting.Key, setting.Min, setting.Max, len(setting.Choices))
			}

		case "choice":
			if len(setting.Choices) == 0 {
				t.Errorf("choice %q has no choices", setting.Key)
			}
		}
	}
}
