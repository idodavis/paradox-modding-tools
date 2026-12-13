package schema

import (
	"maps"
	"slices"
	"strings"
)

// gui.go holds the fixed keys of GUI files and of coats of arms: the keys that declare, the widget
// types the game builds in, and what each property a widget is given means.

// GUITypeKey is the key that declares a widget type, as type x = button { } does.
const GUITypeKey = "type"

// GUIBlockKey is the key that declares a named block, as block "x" { }. A widget of the type or
// template the block is in may replace it with blockoverride and the same name.
const GUIBlockKey = "block"

// guiDeclaringKeys are the keys that declare a definition before a block at the top of a GUI file.
// Its database is GUIDatabasePrefix and the key, as gui.template. The same keys open a group of
// definitions, as types x { }.
var guiDeclaringKeys = []string{GUITypeKey, "local_type", "template", "local_template", GUIBlockKey, "layer"}

// ListGUIDeclaringKeys returns the keys that declare a definition at the top of a GUI file.
func ListGUIDeclaringKeys() []string {
	return slices.Clone(guiDeclaringKeys)
}

// IsGUIDeclaringKey reports whether a key declares a definition at the top of a GUI file.
func IsGUIDeclaringKey(key string) bool {
	return slices.Contains(guiDeclaringKeys, key)
}

// GUIWidgetKey is the key that names any other block at the top of a file. A file's only such
// block, if it writes no name, is named after the file.
const GUIWidgetKey = "name"

// GUIDatabasePrefix is what the name of a GUI database starts with. The key that declares the
// database's definitions follows it.
const GUIDatabasePrefix = "gui."

// GUIWidgetDatabase is the database of the top blocks of a file that no declaring key declares.
// GUIWidgetTypes is the database of the widget types no file declares: the game's built-in ones,
// and those its files build their types on.
const (
	GUIWidgetDatabase = "gui.widget"
	GUIWidgetTypes    = "gui.widget_type"
)

// GUIWidgetTypeCalls is the caller a block's key is when it names a widget type.
const GUIWidgetTypeCalls = "widget"

// GUITemplateCalls is the key that applies a template, as using = x does. GUIBlockCalls is the key
// that replaces a named block that a template or a type declares.
const (
	GUITemplateCalls = "using"
	GUIBlockCalls    = "blockoverride"
)

// GUIContextKey is the key that sets the data context of its block: the object that the data calls
// written in the block start from.
const GUIContextKey = "datacontext"

// GUITextFormats is the database of the formats a text applies with #, as #bold does. GUITextIcons
// is the database of the icons a text writes as @icon!.
const (
	// gui/preload/textformatting.gui:6-7
	GUITextFormats = "gui.format"
	// gui/debug/placeholder_types_templates.gui:346-347
	GUITextIcons = "gui.texticon"
)

// GUIFontKey is the key of a widget whose value names its font, and GUIFontDatabase the database
// of fonts (CK3 and Vic3 fonts/fonts.font, EU5 in_game/fonts/in_game_fonts.font).
const (
	GUIFontKey      = "font"
	GUIFontDatabase = "font.font"
)

// guiEditorFolders are the folders of the game's own GUI editor, as relative paths from a root:
// clausewitz/gui/gui_editor, and the same below EU5's loading_screen stage.
var guiEditorFolders = []string{"gui/gui_editor", "loading_screen/gui/gui_editor"}

// IsInGUIEditor reports whether a file, by its relative path from its root, is one of the game's
// own GUI editor. Its files call data functions no dump lists.
func IsInGUIEditor(relativePath string) bool {
	return slices.ContainsFunc(guiEditorFolders, func(folder string) bool {
		return strings.HasPrefix(relativePath, folder+"/")
	})
}

// A WidgetType is how one of the game's built-in widget types lays out the widgets inside it and
// its own text.
type WidgetType struct {
	Layout WidgetLayout `json:"layout,omitempty"`

	// Clips is whether the widget hides what reaches outside it. Fills is whether it takes all the
	// room of the widget it is in.
	Clips bool `json:"clips,omitempty"`
	Fills bool `json:"fills,omitempty"`

	// OwnSize is whether the widget is as large as it writes, whatever the widgets inside it take.
	OwnSize bool `json:"ownSize,omitempty"`

	CentersText bool `json:"centersText,omitempty"`

	// FoldsHidden is whether a hidden widget inside it takes no room. HiddenSize is whether a
	// hidden widget inside it keeps its room whatever the file writes.
	FoldsHidden bool `json:"foldsHidden,omitempty"`
	HiddenSize  bool `json:"hiddenSize,omitempty"`
}

// A WidgetLayout is how a widget places the widgets inside it, as the Layout group of properties
// sets it. The zero WidgetLayout places each by its own anchors.
type WidgetLayout string

// The layouts of the built-in widget types.
const (
	WidgetLayoutRow    WidgetLayout = "row"
	WidgetLayoutColumn WidgetLayout = "column"
	WidgetLayoutFlow   WidgetLayout = "flow"
	WidgetLayoutGrid   WidgetLayout = "grid"
	WidgetLayoutScroll WidgetLayout = "scroll"
)

// A widgetTypeKey is the key of a built-in widget type, as hbox.
type widgetTypeKey string

// builtinWidgets holds the built-in widget types that place things in a way of their own, as the
// wiki's Interface page and the games' own GUI files show them. Any other type places the widgets
// inside it by their anchors, and keeps the room of a hidden one.
var builtinWidgets = map[widgetTypeKey]WidgetType{
	"barslice":       {Fills: true},
	"button":         {CentersText: true},
	"dynamicgridbox": {Layout: WidgetLayoutGrid, HiddenSize: true},
	"fixedgridbox":   {Layout: WidgetLayoutGrid, HiddenSize: true},
	"flowcontainer":  {Layout: WidgetLayoutFlow},
	"game_button":    {CentersText: true},
	"hbox":           {Layout: WidgetLayoutRow, FoldsHidden: true},
	"pieslice":       {Fills: true},
	"scrollarea":     {Layout: WidgetLayoutScroll, Clips: true},
	"scrollvbox":     {Layout: WidgetLayoutColumn, Clips: true, FoldsHidden: true},
	"treemapslice":   {Fills: true},
	"uberhbox":       {Layout: WidgetLayoutRow, FoldsHidden: true},
	"uberpieslice":   {Fills: true},
	"uberscrollarea": {Layout: WidgetLayoutScroll, Clips: true},
	"ubervbox":       {Layout: WidgetLayoutColumn, FoldsHidden: true},
	"uberwidget":     {OwnSize: true},
	"vbox":           {Layout: WidgetLayoutColumn, FoldsHidden: true},
	"widget":         {OwnSize: true},
}

// ListBuiltinWidgets returns the keys of the built-in widget types that place things in a way of
// their own, sorted.
func ListBuiltinWidgets() []string {
	keys := make([]string, 0, len(builtinWidgets))
	for key := range maps.Keys(builtinWidgets) {
		keys = append(keys, string(key))
	}

	slices.Sort(keys)

	return keys
}

// LookupBuiltinWidget returns how a built-in widget type lays out the widgets inside it in the
// game, and false for a type that places them by their anchors.
func (d *Dialect) LookupBuiltinWidget(key string) (WidgetType, bool) {
	widgetType, ok := builtinWidgets[widgetTypeKey(key)]
	if slices.Contains(d.FoldsHidden, key) {
		widgetType.FoldsHidden, ok = true, true
	}

	return widgetType, ok
}

// A PropertyRow is what one property a widget is given means: what it is called, what a user sets
// it with, and what it does.
type PropertyRow struct {
	Key string `json:"key"`

	// Label is the key said in words.
	Label string `json:"label"`

	PropertyGroup PropertyGroup `json:"propertyGroup"`

	Control PropertyControl `json:"control"`

	// Choices are the values a choice takes.
	Choices []string `json:"choices,omitempty"`

	// Limit is what a number, or each channel of a color, may be.
	Limit PropertyLimit `json:"limit"`

	// ShowsText is whether its value is the widget's one text; of several written, the last wins.
	ShowsText bool `json:"showsText,omitempty"`

	// Repeated is whether the widget keeps every value written, each adding to the ones before.
	Repeated bool `json:"repeated,omitempty"`

	// HidesWidget is whether its no hides the widget; the first written with a value decides.
	HidesWidget bool `json:"hidesWidget,omitempty"`

	// FoldsHidden is whether its yes makes a hidden widget inside the widget take no room.
	FoldsHidden bool `json:"foldsHidden,omitempty"`

	// DrawsPicture is whether its value draws a picture on the widget, and Masks whether its image
	// cuts the widget's picture to a shape.
	DrawsPicture bool `json:"drawsPicture,omitempty"`
	Masks        bool `json:"masks,omitempty"`
}

// A PropertyGroup is the heading a property stands under in the panel, named for what the property
// does.
type PropertyGroup string

// The groups of properties, in the order the panel shows them.
const (
	PropertyGroupSize     PropertyGroup = "size"
	PropertyGroupPosition PropertyGroup = "position"

	// PropertyGroupLayout is how a widget places the widgets inside it.
	PropertyGroupLayout PropertyGroup = "layout"

	PropertyGroupText    PropertyGroup = "text"
	PropertyGroupPicture PropertyGroup = "picture"

	// PropertyGroupShown is whether a widget is shown, and how clearly.
	PropertyGroupShown PropertyGroup = "shown"

	// PropertyGroupScript is what script reads of a widget: its name, its data context and what it
	// runs.
	PropertyGroupScript PropertyGroup = "script"
)

// A PropertyControl is what a user sets a property with.
type PropertyControl string

// The controls of properties.
const (
	ControlText    PropertyControl = "text"
	ControlNumber  PropertyControl = "number"
	ControlBoolean PropertyControl = "boolean"
	ControlColor   PropertyControl = "color"
	ControlChoice  PropertyControl = "choice"

	// ControlPair is two numbers, across and then down, as size = { 100 20 }.
	ControlPair PropertyControl = "pair"

	// ControlAnchor is sides or centers joined by |, as top|hcenter.
	ControlAnchor PropertyControl = "anchor"

	// ControlPicture is an image file, as a texture's path.
	ControlPicture PropertyControl = "picture"

	// ControlDataCall is a data call, as "[GetPlayer]".
	ControlDataCall PropertyControl = "data-call"
)

// A PropertyLimit is the least and the most a number may be. The zero PropertyLimit is none, and a
// Max of 0 is no most.
type PropertyLimit struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// The limits several properties share.
var (
	// unitLimit is what a color's channel is, as jomini reads it, and an alpha, which the page
	// draws as an opacity.
	unitLimit = PropertyLimit{Max: 1}

	// countLimit is what a frame is counted from, and a frame grid's columns and rows.
	countLimit = PropertyLimit{Min: 1}
)

// The choices several properties share.
var (
	layoutPolicies = []string{"fixed", "growing", "shrinking", "preferred", "expanding"}
	sides          = []string{"left", "right"}
)

// guiProperties holds what each property PMT reads means, in the order the panel shows them. Its
// rows are what the wiki's Interface page says of each key unless a row says otherwise. The keys
// of texts, pictures, data calls and showing are what the Visual view reads them as in the games'
// own GUI files. A choice lists the values whose meaning PMT knows.
var guiProperties = []PropertyRow{
	{Key: "size", Label: "Size", PropertyGroup: PropertyGroupSize, Control: ControlPair},
	{Key: "minimumsize", Label: "Minimum size", PropertyGroup: PropertyGroupSize, Control: ControlPair},
	{Key: "maximumsize", Label: "Maximum size", PropertyGroup: PropertyGroupSize, Control: ControlPair},
	{Key: "min_width", Label: "Minimum width", PropertyGroup: PropertyGroupSize, Control: ControlNumber},
	{Key: "min_height", Label: "Minimum height", PropertyGroup: PropertyGroupSize, Control: ControlNumber},
	{Key: "max_width", Label: "Maximum width", PropertyGroup: PropertyGroupSize, Control: ControlNumber},
	{Key: "max_height", Label: "Maximum height", PropertyGroup: PropertyGroupSize, Control: ControlNumber},
	{Key: "autoresize", Label: "Resize to fit", PropertyGroup: PropertyGroupSize, Control: ControlBoolean},
	{Key: "resizeparent", Label: "Resize parent", PropertyGroup: PropertyGroupSize, Control: ControlBoolean},
	{
		Key: "set_parent_size_to_minimum", Label: "Set parent size to minimum", PropertyGroup: PropertyGroupSize,
		Control: ControlBoolean,
	},
	{
		Key: "set_parent_dimension_to_minimum", Label: "Set parent dimension to minimum",
		PropertyGroup: PropertyGroupSize, Control: ControlChoice, Choices: []string{"width", "height"},
	},

	{Key: "position", Label: "Position", PropertyGroup: PropertyGroupPosition, Control: ControlPair},
	{Key: "position_x", Label: "X position", PropertyGroup: PropertyGroupPosition, Control: ControlNumber},
	{Key: "position_y", Label: "Y position", PropertyGroup: PropertyGroupPosition, Control: ControlNumber},
	{Key: "parentanchor", Label: "Parent anchor", PropertyGroup: PropertyGroupPosition, Control: ControlAnchor},
	{Key: "widgetanchor", Label: "Widget anchor", PropertyGroup: PropertyGroupPosition, Control: ControlAnchor},
	{Key: "ignore_layout", Label: "Ignore layout", PropertyGroup: PropertyGroupPosition, Control: ControlBoolean},

	{Key: "spacing", Label: "Spacing", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "margin", Label: "Margin", PropertyGroup: PropertyGroupLayout, Control: ControlPair},
	{Key: "margin_left", Label: "Left margin", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "margin_right", Label: "Right margin", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "margin_top", Label: "Top margin", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "margin_bottom", Label: "Bottom margin", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{
		Key: "layoutpolicy_horizontal", Label: "Horizontal layout policy", PropertyGroup: PropertyGroupLayout,
		Control: ControlChoice, Choices: layoutPolicies,
	},
	{
		Key: "layoutpolicy_vertical", Label: "Vertical layout policy", PropertyGroup: PropertyGroupLayout,
		Control: ControlChoice, Choices: layoutPolicies,
	},
	{
		Key: "layoutstretchfactor_horizontal", Label: "Horizontal stretch factor", PropertyGroup: PropertyGroupLayout,
		Control: ControlNumber,
	},
	{
		Key: "layoutstretchfactor_vertical", Label: "Vertical stretch factor", PropertyGroup: PropertyGroupLayout,
		Control: ControlNumber,
	},
	{Key: "righttoleft", Label: "Right to left", PropertyGroup: PropertyGroupLayout, Control: ControlBoolean},
	{Key: "bottomtotop", Label: "Bottom to top", PropertyGroup: PropertyGroupLayout, Control: ControlBoolean},
	{
		Key: "direction", Label: "Direction", PropertyGroup: PropertyGroupLayout, Control: ControlChoice,
		Choices: []string{"vertical"},
	},
	{Key: "addcolumn", Label: "Add column", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "addrow", Label: "Add row", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{Key: "datamodel_wrap", Label: "Data model wrap", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	{
		Key: "maxhorizontalslots", Label: "Most horizontal slots", PropertyGroup: PropertyGroupLayout,
		Control: ControlNumber,
	},
	{Key: "maxverticalslots", Label: "Most vertical slots", PropertyGroup: PropertyGroupLayout, Control: ControlNumber},
	// observed: a grid fills down a column, and across a row when flipped, as CK3's character
	// window draws its traits
	{Key: "flipdirection", Label: "Flip direction", PropertyGroup: PropertyGroupLayout, Control: ControlBoolean},
	{
		Key: "setitemsizefromcell", Label: "Item size from cell", PropertyGroup: PropertyGroupLayout,
		Control: ControlBoolean,
	},
	{
		Key: "autoresizescrollarea", Label: "Resize scroll area", PropertyGroup: PropertyGroupLayout,
		Control: ControlBoolean,
	},
	{
		Key: "ignoreinvisible", Label: "Ignore hidden widgets", PropertyGroup: PropertyGroupLayout,
		Control: ControlBoolean, FoldsHidden: true,
	},

	{Key: "text", Label: "Text", PropertyGroup: PropertyGroupText, Control: ControlText, ShowsText: true},
	{Key: "raw_text", Label: "Raw text", PropertyGroup: PropertyGroupText, Control: ControlText, ShowsText: true},
	{Key: "title", Label: "Title", PropertyGroup: PropertyGroupText, Control: ControlText},
	// the game's own GUI files
	{Key: "font", Label: "Font", PropertyGroup: PropertyGroupText, Control: ControlText},
	// the game's own GUI files
	{Key: "fontsize", Label: "Font size", PropertyGroup: PropertyGroupText, Control: ControlNumber},
	// observed: the game shows whole a label that fits only below its written size, as Vic3's
	// Unlocked
	{Key: "fontsize_min", Label: "Smallest font size", PropertyGroup: PropertyGroupText, Control: ControlNumber},
	// the game's own GUI files
	{Key: "fontcolor", Label: "Font color", PropertyGroup: PropertyGroupText, Control: ControlColor, Limit: unitLimit},
	{Key: "align", Label: "Align", PropertyGroup: PropertyGroupText, Control: ControlAnchor},
	{Key: "multiline", Label: "Multiline", PropertyGroup: PropertyGroupText, Control: ControlBoolean},
	{Key: "elide", Label: "Elide", PropertyGroup: PropertyGroupText, Control: ControlChoice, Choices: sides},

	{Key: "texture", Label: "Texture", PropertyGroup: PropertyGroupPicture, Control: ControlPicture, DrawsPicture: true},
	{Key: "icon", Label: "Icon", PropertyGroup: PropertyGroupPicture, Control: ControlPicture, DrawsPicture: true},
	{
		Key: "portrait_texture", Label: "Portrait", PropertyGroup: PropertyGroupPicture, Control: ControlDataCall,
		DrawsPicture: true,
	},
	{
		Key: "coat_of_arms", Label: "Coat of arms", PropertyGroup: PropertyGroupPicture, Control: ControlDataCall,
		DrawsPicture: true,
	},
	{Key: "mask", Label: "Mask", PropertyGroup: PropertyGroupPicture, Control: ControlPicture, Masks: true},
	{
		Key: "coat_of_arms_mask", Label: "Coat of arms mask", PropertyGroup: PropertyGroupPicture,
		Control: ControlPicture, Masks: true,
	},
	// observed: a line draws its texture along its points, which only the running game has
	{
		Key: "gfxtype", Label: "Graphics type", PropertyGroup: PropertyGroupPicture, Control: ControlChoice,
		Choices: []string{"linegfx"},
	},
	{
		Key: "fittype", Label: "Fit type", PropertyGroup: PropertyGroupPicture, Control: ControlChoice,
		Choices: []string{"centercrop", "start", "center", "end"},
	},
	{
		Key: "blend_mode", Label: "Blend mode", PropertyGroup: PropertyGroupPicture, Control: ControlChoice,
		Choices: []string{
			"normal", "add", "multiply", "overlay", "colordodge", "darken", "lighten", "alphamultiply", "mask",
		},
	},
	{
		Key: "mirror", Label: "Mirror", PropertyGroup: PropertyGroupPicture, Control: ControlChoice,
		Choices: []string{"horizontal", "vertical", "both"},
	},
	{
		Key: "spritetype", Label: "Sprite type", PropertyGroup: PropertyGroupPicture, Control: ControlChoice,
		Choices: []string{"corneredtiled"},
	},
	{Key: "color", Label: "Color", PropertyGroup: PropertyGroupPicture, Control: ControlColor, Limit: unitLimit},
	{Key: "tintcolor", Label: "Tint color", PropertyGroup: PropertyGroupPicture, Control: ControlColor, Limit: unitLimit},
	{Key: "texture_density", Label: "Texture density", PropertyGroup: PropertyGroupPicture, Control: ControlNumber},
	{Key: "framesize", Label: "Frame size", PropertyGroup: PropertyGroupPicture, Control: ControlPair},
	{
		Key: "frame_grid", Label: "Frame grid", PropertyGroup: PropertyGroupPicture, Control: ControlPair,
		Limit: countLimit,
	},
	{Key: "upframe", Label: "Up frame", PropertyGroup: PropertyGroupPicture, Control: ControlNumber, Limit: countLimit},
	{Key: "frame", Label: "Frame", PropertyGroup: PropertyGroupPicture, Control: ControlNumber, Limit: countLimit},
	{Key: "spriteborder", Label: "Sprite border", PropertyGroup: PropertyGroupPicture, Control: ControlPair},
	{
		Key: "spriteborder_left", Label: "Left sprite border", PropertyGroup: PropertyGroupPicture,
		Control: ControlNumber,
	},
	{
		Key: "spriteborder_right", Label: "Right sprite border", PropertyGroup: PropertyGroupPicture,
		Control: ControlNumber,
	},
	{
		Key: "spriteborder_top", Label: "Top sprite border", PropertyGroup: PropertyGroupPicture,
		Control: ControlNumber,
	},
	{
		Key: "spriteborder_bottom", Label: "Bottom sprite border", PropertyGroup: PropertyGroupPicture,
		Control: ControlNumber,
	},

	{Key: "visible", Label: "Visible", PropertyGroup: PropertyGroupShown, Control: ControlBoolean, HidesWidget: true},
	{
		Key: "visible_at_creation", Label: "Visible at creation", PropertyGroup: PropertyGroupShown,
		Control: ControlBoolean, HidesWidget: true,
	},
	{Key: "alpha", Label: "Alpha", PropertyGroup: PropertyGroupShown, Control: ControlNumber, Limit: unitLimit},

	{Key: GUIWidgetKey, Label: "Name", PropertyGroup: PropertyGroupScript, Control: ControlText},
	{
		Key: GUIContextKey, Label: "Data context", PropertyGroup: PropertyGroupScript, Control: ControlDataCall,
		Repeated: true,
	},
	{Key: "onclick", Label: "On click", PropertyGroup: PropertyGroupScript, Control: ControlDataCall, Repeated: true},
	{Key: "on_start", Label: "On start", PropertyGroup: PropertyGroupScript, Control: ControlDataCall, Repeated: true},
}

// ListGUIProperties returns what each property PMT reads means, in the order the panel shows them.
func ListGUIProperties() []PropertyRow {
	return slices.Clone(guiProperties)
}

// LookupGUIProperty returns what a property means, by its key in any letter case, and false for a
// key PMT does not read.
func LookupGUIProperty(key string) (PropertyRow, bool) {
	key = strings.ToLower(key)
	position := slices.IndexFunc(guiProperties, func(property PropertyRow) bool { return property.Key == key })
	if position < 0 {
		return PropertyRow{}, false
	}

	return guiProperties[position], true
}

// CoatDatabase is the database of coats of arms, CoatColorsDatabase the database of the colors a
// coat names, and CoatListsDatabase the database of the lists a coat names with list "x".
const (
	CoatDatabase       = "coat_of_arms/coat_of_arms"
	CoatColorsDatabase = "named_colors"
	CoatListsDatabase  = "coat_of_arms/template_lists"
)

// CoatBackgroundKey is the key of a coat's background, which the games write as pattern. It is
// drawn under every emblem and has no instances.
const CoatBackgroundKey = "pattern"

// CoatTextureKey is the key of an emblem's texture.
const CoatTextureKey = "texture"

// A coatKey is a key of a coat of arms.
type coatKey string

// coatTextureFolders holds, for each key of a coat that names a texture, the folder of the
// texture's files, as the games' gfx/coat_of_arms folders hold them.
var coatTextureFolders = map[coatKey]string{
	"colored_emblem":  "gfx/coat_of_arms/colored_emblems",
	CoatBackgroundKey: "gfx/coat_of_arms/patterns",
	"textured_emblem": "gfx/coat_of_arms/textured_emblems",
}

// LookupCoatTextureFolder returns the folder of the textures a key of a coat names, and false for a
// key that names none.
func LookupCoatTextureFolder(key string) (string, bool) {
	folder, ok := coatTextureFolders[coatKey(key)]

	return folder, ok
}

// coatSlots are the keys of the colors a coat or one of its layers writes, in order. The game draws
// a coat with the first three; an emblem names a coat's color4 (EU5 00_random_countries.txt:30-31,
// 69, Vic3 01_subs.txt:235).
var coatSlots = []string{"color1", "color2", "color3", "color4", "color5"}

// ListCoatSlots returns the keys of the colors a coat or one of its layers writes, in order.
func ListCoatSlots() []string {
	return slices.Clone(coatSlots)
}

// IsCoatSlot reports whether a key, in any letter case, is one of the colors a coat or one of its
// layers writes.
func IsCoatSlot(key string) bool {
	return slices.ContainsFunc(coatSlots, func(slot string) bool { return strings.EqualFold(slot, key) })
}
