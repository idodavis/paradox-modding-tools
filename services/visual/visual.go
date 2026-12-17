// Package visual is the service of the Visual view: coats of arms and image files as pictures.
//
// A coat file's view asks [Service.ResolveCoat] for the coat the caret is in. It is given the
// layers with each texture, each color and each instance worked out, so that it only paints them,
// and asks again when [workspace.EventFilesChanged] is sent. [Service.ListCoatChoices] gives what
// its pickers offer.
//
// Every change of a coat is a call that returns the edit that makes it. The view hands that to
// [workspace.Service.ApplyEdit], so a coat's change is undone as any other is, and one of a file
// that may not be changed is refused there. [Service.AddLayer], [Service.MoveLayer],
// [Service.AddInstances], [Service.SetProperties], [Service.RemoveBlocks] and [Service.PasteCoat]
// change a coat of a file, and [Service.CreateCoat] and [Service.CopyCoat] make a file in a mod.
//
// An image file's view is given the facts of the file by [Service.ReadImage]. The dialog of Save as
// DDS asks [Service.DescribeDDS] what it would save, and [Service.WriteDDS] saves it.
// [Service.WritePNG] saves the picture the view painted.
package visual

import "paradox-modding-tools/services/workspace"

// A Service answers for the coats of arms and the image files of the open workspace.
type Service struct {
	workspace *workspace.Service
}

// NewService returns a Service for the workspace that is open in another.
func NewService(workspace *workspace.Service) *Service { return &Service{workspace: workspace} }
