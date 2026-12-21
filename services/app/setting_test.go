package app

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const settingsConfig = `{
	"workspaces": [{"id": "a", "settings": {"code.minimap": false}}],
	"settings": {"code.minimap": true, "code.wordWrap": true}
}`

func TestService_ListSettings(t *testing.T) {
	service := makeService(t, settingsConfig)

	tests := []struct {
		workspaceID string
		key         SettingKey
		want        Setting
	}{
		{key: "code.wordWrap", want: Setting{Value: true, AppValue: true, IsChanged: true}},
		{key: "code.folding", want: Setting{Value: true, AppValue: true}},
		{workspaceID: "a", key: "code.minimap", want: Setting{Value: false, AppValue: true, IsChanged: true, IsOwn: true}},
		{workspaceID: "a", key: "code.wordWrap", want: Setting{Value: true, AppValue: true, IsChanged: true}},
	}

	for _, test := range tests {
		settings, err := service.ListSettings(test.workspaceID)
		if err != nil {
			t.Fatalf("ListSettings(%q) returned an error: %v", test.workspaceID, err)
		}

		position := slices.IndexFunc(settings, func(setting Setting) bool { return setting.Key == test.key })
		if position < 0 {
			t.Fatalf("ListSettings(%q) has no setting %q", test.workspaceID, test.key)
		}

		listed := settings[position]
		got := Setting{Value: listed.Value, AppValue: listed.AppValue, IsChanged: listed.IsChanged, IsOwn: listed.IsOwn}
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ListSettings(%q) values of %q mismatch (-want +got):\n%s", test.workspaceID, test.key, diff)
		}
	}

	if _, err := service.ListSettings("b"); err == nil {
		t.Error(`ListSettings("b") of a workspace that is not there returned no error`)
	}
}

func TestService_SaveSetting(t *testing.T) {
	service := makeService(t, settingsConfig)

	tests := []struct {
		key         SettingKey
		value       any
		workspaceID string
		wantErr     bool
	}{
		{key: "code.folding", value: false},
		{key: "code.folding", value: "no", wantErr: true},
		{key: "none.such", value: true, wantErr: true},
		{key: "appearance.scale", value: float64(110), workspaceID: "a"},
		{key: "appearance.scale", value: float64(115), wantErr: true},
		{key: PortSetting, value: float64(80), wantErr: true},
		{key: PortSetting, value: float64(5000), workspaceID: "a", wantErr: true},
		{key: LanguageSetting, value: "french", wantErr: true},
		{key: LanguageSetting, value: "french", workspaceID: "a"},
		{key: "code.folding", value: true, workspaceID: "b", wantErr: true},
	}

	for _, test := range tests {
		err := service.SaveSetting(test.key, test.value, test.workspaceID)
		if gotErr := err != nil; gotErr != test.wantErr {
			t.Errorf("SaveSetting(%q, %v, %q) error = %v, want error presence = %t",
				test.key, test.value, test.workspaceID, err, test.wantErr)
		}
	}

	config := service.config.Config()
	want := map[SettingKey]any{"code.minimap": true, "code.wordWrap": true, "code.folding": false}
	if diff := cmp.Diff(want, config.Settings); diff != "" {
		t.Errorf("after the saves, the app's settings mismatch (-want +got):\n%s", diff)
	}

	want = map[SettingKey]any{"code.minimap": false, "appearance.scale": float64(110), LanguageSetting: "french"}
	if diff := cmp.Diff(want, config.Workspaces[0].Settings); diff != "" {
		t.Errorf("after the saves, the workspace's settings mismatch (-want +got):\n%s", diff)
	}
}

func TestService_ResetSettings(t *testing.T) {
	service := makeService(t, settingsConfig)

	if err := service.ResetSettings([]SettingKey{"code.minimap", "code.folding"}, ""); err != nil {
		t.Fatalf(`ResetSettings(code.minimap, code.folding, "") returned an error: %v`, err)
	}
	if err := service.ResetSettings([]SettingKey{"code.minimap"}, "a"); err != nil {
		t.Fatalf(`ResetSettings(code.minimap, "a") returned an error: %v`, err)
	}

	config := service.config.Config()
	if diff := cmp.Diff(map[SettingKey]any{"code.wordWrap": true}, config.Settings); diff != "" {
		t.Errorf("after the resets, the app's settings mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[SettingKey]any{}, config.Workspaces[0].Settings); diff != "" {
		t.Errorf("after the resets, the workspace's settings mismatch (-want +got):\n%s", diff)
	}
}

func TestReadSetting(t *testing.T) {
	tests := []struct {
		settings []map[SettingKey]any
		want     int
	}{
		{want: 47820},
		{settings: []map[SettingKey]any{{PortSetting: 2}}, want: 2},
		{settings: []map[SettingKey]any{{PortSetting: float64(3)}}, want: 3},
		{settings: []map[SettingKey]any{{PortSetting: "four"}}, want: 47820},
		{settings: []map[SettingKey]any{nil, {PortSetting: 5}}, want: 5},
		{settings: []map[SettingKey]any{{PortSetting: 6}, {PortSetting: 5}}, want: 6},
	}

	for _, test := range tests {
		if got := ReadSetting[int](PortSetting, test.settings...); got != test.want {
			t.Errorf("ReadSetting(%q, %v) = %d, want %d", PortSetting, test.settings, got, test.want)
		}
	}

	settings := map[SettingKey]any{ShellAllowedSetting: []any{"git", "npm"}}
	got, want := ReadSetting[[]string](ShellAllowedSetting, settings), []string{"git", "npm"}
	if !slices.Equal(got, want) {
		t.Errorf("ReadSetting(%q, %v) = %q, want %q", ShellAllowedSetting, settings, got, want)
	}
}
