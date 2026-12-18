package agent

// describeSystem returns the names of Linux, where Node's archive has its programs in bin and lib.
func describeSystem() systemNames {
	return systemNames{
		registryKey: "linux-x86_64",
		nodeArchive: "node-%s-linux-x64.tar.gz",
		nodePath:    "bin/node",
		npmPath:     "lib/node_modules/npm/bin/npm-cli.js",
	}
}
