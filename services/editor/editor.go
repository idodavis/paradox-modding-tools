// Package editor is the service of Code's editor and of the explorer's Definitions side: what the
// script of the open workspace says, asked by a database, a file or a caret.
//
// The explorer's Definitions side asks [Service.ListDatabases] for the databases of every root it
// has open, and [Service.ListDefinitions] for what every open database and subgroup holds, each in
// one call. It asks again when [workspace.EventFilesChanged] tells of a change on disk.
//
// Problems, the editors' underlines and the status bar's tally are [Service.ListFindings] of the
// files that are open in a tab, asked again at each [workspace.EventFilesChanged], which typing
// sends too. The light bulb asks [Service.ListFixes] for the fixes of the findings under the
// caret, each an edit for [workspace.Service.ApplyEdit].
//
// An editor draws a file by four calls, each asked again when the file's text changes:
// [Service.ListTokens] for the colors of the lines in view, and of the whole file before it is
// first shown, [Service.ListHints] for what stands beside the code of those lines,
// [Service.ListFolds] and [Service.ListColors]. The numbers of ListTokens count the bound
// Category, so the frontend asks nothing for what they stand for.
//
// The hover card, the word's menu, go to definition, the tip and the breadcrumbs' keys all read
// [Service.DescribeCaret], asked where the pointer rests and where the caret moves to. A peek asks
// [Service.ListReferences] for every place that names a definition, and the breadcrumbs' menu of a
// file asks [Service.ListFileDefinitions].
//
// While a file is typed in, the editor asks [Service.ListCompletions] for its completion list and
// the grey text ahead of the caret, and [Service.DescribeSignature] for the signature help.
//
// Format document calls [Service.Format] and the rename box [Service.Rename], and a color's
// picker asks [Service.Recolor] for the text it writes in place of a color block. In a file of the
// game or of an external mod, "Override in a mod" calls [Service.Override], which copies the
// definition a [loadorder.Caret] names as its Override into a mod.
//
// A Sheet asks [Service.OpenSheet] for the columns and headings of the definitions of a file or of
// a database, [Service.ListSheetRows] for the rows in view, searched, filtered and sorted, and
// [Service.ListSheetDefinitions] for every row that fits when all are ticked; it asks again when
// [workspace.EventFilesChanged] tells of a change. A cell holds the first statement of a block
// alone, and the card of a clicked one asks [Service.OpenSheetBlock] for the rest. Cells typed,
// pasted, filled or cleared call [Service.WriteValues], and its ticked definitions
// [Service.DeleteDefinitions] and [Service.MoveDefinitions]; Copy reads their script by
// [Service.ReadDefinitions] and Paste adds it by [Service.PasteDefinitions]. The New dialog asks
// [Service.Define] at each change of what is typed in it, and applies the fix of the last answer.
//
// Each call that changes files makes its edit by [workspace.Service.ApplyEdit], as the user's own,
// and returns the edit that undoes it. Every answer is the open workspace's LoadOrder's, so it
// counts what is typed and not yet saved. The service keeps the rows of the four Sheets asked last,
// and reads again only the files whose text has changed since. A call with no workspace open
// returns that error.
package editor

import (
	"sync"

	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// A Service answers for the script of the open workspace.
type Service struct {
	config    *app.ConfigFile
	workspace *workspace.Service

	mu     sync.Mutex
	sheets []*keptSheet // the Sheets asked last, the last first; guarded by mu
}

// NewService returns a Service for the workspace that is open in another, which reads the settings
// of the config.
func NewService(config *app.ConfigFile, workspace *workspace.Service) *Service {
	return &Service{config: config, workspace: workspace}
}
