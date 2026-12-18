package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
)

func TestService_FindNode(t *testing.T) {
	service, _ := makeService(t, nil)
	if got := service.FindNode(); got != (Node{}) {
		t.Errorf("FindNode() with no Node = %+v, want none", got)
	}

	system := describeSystem()
	folder := filepath.Join(service.resolveInstalls(nodeID), "a")
	nodePath, npmPath := files.Join(folder, system.nodePath), files.Join(folder, system.npmPath)
	writeFile(t, folder, system.nodePath, "")
	writeFile(t, folder, system.npmPath, "")
	writeFile(t, folder, installFile,
		fmt.Sprintf(`{"version": "24.1.0", "program": %q, "installedAt": "2026-12-17T10:00:00Z"}`, system.nodePath))

	want := Node{Path: nodePath, Version: "24.1.0", IsOwn: true, npmPath: npmPath}
	if got := service.FindNode(); got != want {
		t.Errorf("FindNode() = %+v, want PMT's own copy, %+v", got, want)
	}
}

func TestFindSum(t *testing.T) {
	const sums = "aa  node-v24.1.0.tar.gz\nbb  node-v24.1.0-win-x64.zip\ncc  win-x64/node.exe\n"

	tests := []struct {
		name   string
		want   string
		wantOK bool
	}{
		{name: "node-v24.1.0-win-x64.zip", want: "bb", wantOK: true},
		{name: "node.exe"},
	}

	for _, test := range tests {
		if got, ok := findSum(sums, test.name); got != test.want || ok != test.wantOK {
			t.Errorf("findSum(%q) = %q, %t, want %q, %t", test.name, got, ok, test.want, test.wantOK)
		}
	}
}

func TestUnpack(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if _, err := writer.Create("node-v24/node.exe"); err != nil {
		t.Fatalf("add a file to the zip: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close the zip: %v", err)
	}

	tests := []struct {
		name     string
		content  []byte
		wantFile string
		wantErr  bool
	}{
		{name: "node.zip", content: buffer.Bytes(), wantFile: "node.exe"},
		{name: "agy.exe", content: []byte("program"), wantFile: "agy.exe"},
		{name: "broken.zip", content: []byte("no zip"), wantErr: true},
		{name: "broken.tar.gz", content: []byte("no tar"), wantErr: true},
	}

	for _, test := range tests {
		folder := t.TempDir()
		if err := unpack(test.name, test.content, folder); (err != nil) != test.wantErr {
			t.Errorf("unpack(%q) = %v, want error presence = %t", test.name, err, test.wantErr)
		}
		if test.wantFile != "" && !files.IsFile(filepath.Join(folder, test.wantFile)) {
			t.Errorf("unpack(%q) wrote no %s", test.name, test.wantFile)
		}
	}
}

func TestFindScript(t *testing.T) {
	tests := []struct {
		name    string
		agent   OfferedAgent
		scripts string
		want    string
		wantErr bool
	}{
		{
			name: "named", agent: OfferedAgent{npmPackage: "@github/a", script: "dist/a.js"},
			want: "node_modules/@github/a/dist/a.js",
		},
		{name: "path", scripts: `"./a.js"`, want: "node_modules/@maker/agent/a.js"},
		{name: "by_name", scripts: `{"agent": "dist/a.js"}`, want: "node_modules/@maker/agent/dist/a.js"},
		{name: "two", scripts: `{"agent": "a.js", "other": "b.js"}`, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			writeFile(t, folder, "package.json", `{"dependencies": {"@maker/agent": "^1.0.0"}}`)
			writeFile(t, folder, "node_modules/@maker/agent/package.json", `{"bin": `+test.scripts+`}`)

			got, err := findScript(&test.agent, folder)
			if got != test.want || (err != nil) != test.wantErr {
				t.Errorf("findScript() = %q, %v, want %q and error presence = %t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestService_UninstallAgent(t *testing.T) {
	const id = "claude-acp"
	service, _ := makeService(t, nil)
	installs := service.resolveInstalls(id)
	writeFile(t, installs, "a/"+installFile, "{}")

	if err := service.UninstallAgent(id); err == nil || !files.IsFolder(installs) {
		t.Errorf("UninstallAgent() with a session open = %v, want an error and the agent kept", err)
	}

	service.running = nil
	if err := service.UninstallAgent(id); err != nil || files.IsFolder(installs) {
		t.Errorf("UninstallAgent() = %v, want the agent gone", err)
	}
	if err := service.UninstallAgent("gone"); err == nil {
		t.Error("UninstallAgent() of an agent PMT does not offer returned no error")
	}
}

func TestService_findInstall(t *testing.T) {
	const id = "codex-acp"
	service, _ := makeService(t, nil)
	if got, ok := service.findInstall(id); ok {
		t.Errorf("findInstall() with nothing installed = %+v, want none", got)
	}

	installs := service.resolveInstalls(id)
	writeFile(t, installs, "old/"+installFile, `{"version": "1.0.0", "installedAt": "2026-12-16T10:00:00Z"}`)
	writeFile(t, installs, "new/"+installFile, `{"version": "1.1.0", "installedAt": "2026-12-17T10:00:00Z"}`)
	writeFile(t, installs, "unfinished/agent.js", "")

	if got, ok := service.findInstall(id); !ok || got.Version != "1.1.0" || got.folder != filepath.Join(installs, "new") {
		t.Errorf("findInstall() = %+v, %t, want the version 1.1.0", got, ok)
	}
}

func TestService_install(t *testing.T) {
	const id = "antigravity-acp"
	service, _ := makeService(t, nil)
	install := func(version, programName string, workErr error) error {
		return service.install(id, "Antigravity", func(_ context.Context, folder string, _ progressReport) (agentInstall, error) {
			writeFile(t, folder, "agy", version)
			if err := service.install(id, "Antigravity", nil); err == nil {
				t.Error("install() while the same is installed returned no error")
			}

			return agentInstall{Version: version, Program: programName}, workErr
		})
	}

	if err := install("1.0.0", "agy", nil); err != nil {
		t.Fatalf("install() returned an error: %v", err)
	}
	first, _ := service.findInstall(id)
	if err := install("2.0.0", "agy", os.ErrPermission); !errors.Is(err, os.ErrPermission) {
		t.Errorf("install() that fails = %v, want %v", err, os.ErrPermission)
	}
	if err := install("2.0.0", "other", nil); err == nil {
		t.Error("install() without the program it names returned no error")
	}
	if got, _ := service.findInstall(id); got.folder != first.folder {
		t.Errorf("after two that failed the install is %+v, want the first, %+v", got, first)
	}

	// The one a session runs on stays until the next install.
	agent, err := lookupOffered(id)
	if err != nil {
		t.Fatalf("lookupOffered(%q) returned an error: %v", id, err)
	}
	service.running = []*runningAgent{{agent: agent, installFolder: first.folder, process: &program.Process{}}}
	if err := install("2.0.0", "agy", nil); err != nil {
		t.Fatalf("install() of a newer version returned an error: %v", err)
	}
	if got, _ := service.findInstall(id); got.Version != "2.0.0" || !files.IsFolder(first.folder) {
		t.Errorf("findInstall() = %+v with the running one there = %t, want 2.0.0 and true", got, files.IsFolder(first.folder))
	}

	service.running = nil
	if err := install("3.0.0", "agy", nil); err != nil {
		t.Fatalf("install() of a third version returned an error: %v", err)
	}
	if folders := listFolders(service.resolveInstalls(id)); len(folders) != 1 {
		t.Errorf("after the last install there are the folders %q, want its own alone", folders)
	}
}

func TestParseNewest(t *testing.T) {
	binary := fmt.Sprintf(`{%q: {"archive": "https://a/agy.tar.gz", "cmd": "./agy", "sha256": "aa", "args": ["acp"]}}`,
		describeSystem().registryKey)
	registry := `{"agents": [
		{"id": "claude-acp", "version": "1.0.0", "description": "Claude", "distribution": {"npx": {"package": "@a/claude@1.0.0", "args": ["--acp"]}}},
		{"id": "antigravity-acp", "version": "1.5.30", "distribution": {"binary": ` + binary + `}},
		{"id": "codex-acp", "version": "1.0.0", "distribution": {"binary": ` + binary + `}}
	]}`

	tests := []struct {
		id      string
		content string
		want    newestVersion
		wantErr bool
	}{
		{
			id: "claude-acp", content: registry,
			want: newestVersion{version: "1.0.0", description: "Claude", packageName: "@a/claude@1.0.0", arguments: []string{"--acp"}},
		},
		{
			id: "antigravity-acp", content: registry,
			want: newestVersion{
				version: "1.5.30", archive: "https://a/agy.tar.gz", sum: "aa", program: "agy", arguments: []string{"acp"},
			},
		},
		{id: "codex-acp", content: registry, wantErr: true},
		{id: "github-copilot-cli", content: registry, wantErr: true},
		{id: "claude-acp", content: "no registry", wantErr: true},
		{
			id: "copilot-language-server", content: `{"version": "1.2.0", "description": "Completion"}`,
			want: newestVersion{
				version: "1.2.0", description: "Completion", packageName: "@github/copilot-language-server@1.2.0",
			},
		},
	}

	for _, test := range tests {
		agent, err := lookupOffered(test.id)
		if err != nil {
			t.Fatalf("lookupOffered(%q) returned an error: %v", test.id, err)
		}

		got, err := parseNewest(agent, []byte(test.content))
		if diff := cmp.Diff(test.want, got, cmp.AllowUnexported(newestVersion{})); diff != "" || (err != nil) != test.wantErr {
			t.Errorf("parseNewest(%s) error = %v, want error presence = %t, and mismatch (-want +got):\n%s", test.id, err, test.wantErr, diff)
		}
	}
}
