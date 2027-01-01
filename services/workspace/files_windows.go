package workspace

import (
	"errors"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

// listCopiedFiles reads the clipboard's file list, which Explorer's copy and cut write.
func listCopiedFiles() ([]string, error) {
	const allFiles = 0xFFFFFFFF // asks DragQueryFile for the count

	// The thread that opens the clipboard must read and close it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if !w32.IsClipboardFormatAvailable(w32.CF_HDROP) {
		return nil, nil
	}

	for started := time.Now(); !w32.OpenClipboard(0); time.Sleep(time.Millisecond) {
		if time.Since(started) > time.Second {
			return nil, errors.New("another program is using the clipboard")
		}
	}
	defer w32.CloseClipboard()

	list := w32.HDROP(w32.GetClipboardData(w32.CF_HDROP))
	_, count := w32.DragQueryFile(list, allFiles)
	paths := make([]string, count)
	for position := range paths {
		paths[position], _ = w32.DragQueryFile(list, uint(position))
	}

	return paths, nil
}
