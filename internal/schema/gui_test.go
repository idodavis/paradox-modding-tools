package schema

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/game"
)

func TestListGUIDeclaringKeys(t *testing.T) {
	want := []string{"type", "local_type", "template", "local_template", "block", "layer"}
	if got := ListGUIDeclaringKeys(); !slices.Equal(got, want) {
		t.Errorf("ListGUIDeclaringKeys() = %q, want %q", got, want)
	}
}

func TestIsInGUIEditor(t *testing.T) {
	tests := []struct {
		relativePath string
		want         bool
	}{
		{relativePath: "gui/gui_editor/editor.gui", want: true},
		{relativePath: "loading_screen/gui/gui_editor/editor.gui", want: true},
		{relativePath: "gui/frontend.gui", want: false},
		{relativePath: "gui/gui_editor_extra/editor.gui", want: false},
	}

	for _, test := range tests {
		if got := IsInGUIEditor(test.relativePath); got != test.want {
			t.Errorf("IsInGUIEditor(%q) = %v, want %v", test.relativePath, got, test.want)
		}
	}
}

func TestListBuiltinWidgets(t *testing.T) {
	got := ListBuiltinWidgets()
	if len(got) != len(builtinWidgets) || !slices.IsSorted(got) || !slices.Contains(got, "hbox") {
		t.Errorf("ListBuiltinWidgets() = %q, want every built-in widget type's key once, sorted", got)
	}
}

func TestDialect_LookupBuiltinWidget(t *testing.T) {
	tests := []struct {
		id     game.ID
		key    string
		want   WidgetType
		wantOK bool
	}{
		{id: game.CK3, key: "hbox", want: WidgetType{Layout: WidgetLayoutRow, FoldsHidden: true}, wantOK: true},
		{id: game.CK3, key: "flowcontainer", want: WidgetType{Layout: WidgetLayoutFlow}, wantOK: true},
		{id: game.Vic3, key: "flowcontainer", want: WidgetType{Layout: WidgetLayoutFlow, FoldsHidden: true}, wantOK: true},
		{id: game.CK3, key: "textbox", wantOK: false},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		got, ok := dialect.LookupBuiltinWidget(test.key)
		if got != test.want || ok != test.wantOK {
			t.Errorf("LookupBuiltinWidget(%q) of %q = %+v, %v, want %+v, %v", test.key, test.id, got, ok, test.want, test.wantOK)
		}
	}
}

func TestListGUIProperties(t *testing.T) {
	groups := []PropertyGroup{
		PropertyGroupSize, PropertyGroupPosition, PropertyGroupLayout, PropertyGroupText, PropertyGroupPicture,
		PropertyGroupShown, PropertyGroupScript,
	}

	properties := ListGUIProperties()
	keys := map[string]bool{}
	for position, property := range properties {
		if keys[property.Key] || property.Label == "" || property.Control == "" {
			t.Errorf("ListGUIProperties() row %q is listed twice, or has no label or no control", property.Key)
		}

		keys[property.Key] = true
		if position > 0 && slices.Index(groups, property.PropertyGroup) < slices.Index(groups, properties[position-1].PropertyGroup) {
			t.Errorf("ListGUIProperties() lists %q of %q after a row of a later group", property.Key, property.PropertyGroup)
		}
	}
}

func TestLookupGUIProperty(t *testing.T) {
	tests := []struct {
		key    string
		want   PropertyRow
		wantOK bool
	}{
		{
			key:    "visible",
			want:   PropertyRow{Key: "visible", Label: "Visible", PropertyGroup: PropertyGroupShown, Control: ControlBoolean, HidesWidget: true},
			wantOK: true,
		},
		{
			key:    "Alpha",
			want:   PropertyRow{Key: "alpha", Label: "Alpha", PropertyGroup: PropertyGroupShown, Control: ControlNumber, Limit: PropertyLimit{Max: 1}},
			wantOK: true,
		},
		{
			key:    "frame",
			want:   PropertyRow{Key: "frame", Label: "Frame", PropertyGroup: PropertyGroupPicture, Control: ControlNumber, Limit: PropertyLimit{Min: 1}},
			wantOK: true,
		},
		{key: "unknown_key", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupGUIProperty(test.key)
		if got.Key != test.want.Key || got.Label != test.want.Label || got.PropertyGroup != test.want.PropertyGroup ||
			got.Control != test.want.Control || got.Limit != test.want.Limit || got.HidesWidget != test.want.HidesWidget ||
			ok != test.wantOK {
			t.Errorf("LookupGUIProperty(%q) = %+v, %v, want %+v, %v", test.key, got, ok, test.want, test.wantOK)
		}
	}
}

func TestLookupCoatTextureFolder(t *testing.T) {
	tests := []struct {
		key    string
		want   string
		wantOK bool
	}{
		{key: CoatBackgroundKey, want: "gfx/coat_of_arms/patterns", wantOK: true},
		{key: "colored_emblem", want: "gfx/coat_of_arms/colored_emblems", wantOK: true},
		{key: "color1", want: "", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupCoatTextureFolder(test.key)
		if got != test.want || ok != test.wantOK {
			t.Errorf("LookupCoatTextureFolder(%q) = %q, %v, want %q, %v", test.key, got, ok, test.want, test.wantOK)
		}
	}
}

func TestListCoatSlots(t *testing.T) {
	want := []string{"color1", "color2", "color3", "color4", "color5"}
	if got := ListCoatSlots(); !slices.Equal(got, want) {
		t.Errorf("ListCoatSlots() = %q, want %q", got, want)
	}
}
