package agent

// describeSystem returns the names of Windows, where Node's archive has its programs at its top.
func describeSystem() systemNames {
	return systemNames{
		registryKey: "windows-x86_64",
		nodeArchive: "node-%s-win-x64.zip",
		nodePath:    "node.exe",
		npmPath:     "node_modules/npm/bin/npm-cli.js",
	}
}
