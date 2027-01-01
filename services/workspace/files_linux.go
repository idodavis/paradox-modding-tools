package workspace

// listCopiedFiles returns none, since Wails reads only text from Linux's clipboard.
func listCopiedFiles() ([]string, error) { return nil, nil }
