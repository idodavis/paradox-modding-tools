// Package editor is the service of Code's editor and of the explorer's Definitions side: what the
// script of the open workspace says, asked by a database, a file or a caret.
//
// The explorer's Definitions side asks [Service.ListDatabases] for the databases of every root it
// has open, and [Service.ListDefinitions] for what every open database and group holds, each in
// one call. It asks again when [workspace.EventFilesChanged] tells of a change on disk.
//
// Problems, the editors' underlines and the status bar's tally are [Service.ListFindings] of the
// files that are open in a tab, asked again at each [workspace.EventFilesChanged], which typing
// sends too. The light bulb asks [Service.FindFixes] for the fixes of the findings under the
// caret, each an edit for [workspace.Service.ApplyEdit].
//
// An editor draws a file by four calls, each asked again when the file's text changes:
// [Service.ListTokens] for the colors of the lines in view, and of the whole file before it is
// first shown, [Service.ListHints] for what stands beside the code of those lines,
// [Service.ListFolds] and [Service.ListColors]. [Service.ListCategories] is asked once, for what
// the numbers of ListTokens stand for.
//
// The hover card, the word's menu, go to definition, the tip and the breadcrumbs' keys all read
// [Service.DescribeCaret], asked where the pointer rests and where the caret moves to. A peek and
// the Search view ask [Service.ListReferences] for every place that names a definition, and the
// breadcrumbs' menu of a file asks [Service.ListFileDefinitions].
//
// While a file is typed in, the editor asks [Service.ListCompletions] for its completion list and
// the grey text ahead of the caret, and [Service.DescribeSignature] for the signature help.
//
// Format document asks [Service.Format] for its edit and the rename box [Service.Rename] for its
// own, each of which [workspace.Service.ApplyEdit] makes, and a color's picker asks
// [Service.Recolor] for the text it writes in place of a color block. In a file of the game or of
// an external mod, "Override in a mod" asks [Service.Override] for the edit that copies the
// definition a [Caret] names as its Override into a mod.
//
// Every answer is the open workspace's LoadOrder's, so it counts what is typed and not yet saved.
// The service keeps nothing and changes no file. A call with no workspace open returns that error.
package editor

import (
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// A Service answers for the script of the open workspace.
type Service struct {
	config    *app.ConfigFile
	workspace *workspace.Service
}

// NewService returns a Service for the workspace that is open in another, which reads the settings
// of the config.
func NewService(config *app.ConfigFile, workspace *workspace.Service) *Service {
	return &Service{config: config, workspace: workspace}
}

// readSetting returns what a setting is for the open workspace: what the workspace sets it to,
// else the config's.
func readSetting[T any](config *app.Config, open *workspace.OpenWorkspace, key app.SettingKey) T {
	var own map[app.SettingKey]any
	if saved, err := config.LookupWorkspace(open.ID); err == nil {
		own = saved.Settings
	}

	return app.ReadSetting[T](key, own, config.Settings)
}
