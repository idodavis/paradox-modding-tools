package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
)

// A Node is the Node that PMT runs the agents on.
type Node struct {
	// Path is the path of its program, and "" where there is none the agents can run on.
	Path    string `json:"path"`
	Version string `json:"version"`

	// IsOwn is whether it is the copy PMT downloaded.
	IsOwn bool `json:"isOwn"`

	// SystemVersion is the version of the Node the user has, and "" where they have none. It is
	// not used where it is too old or has no npm beside it.
	SystemVersion string `json:"systemVersion"`

	npmPath string
}

// nodeID is the id PMT's own copy of Node is installed under, beside those of the agents.
const nodeID = "node"

// oldestNode is the oldest version of Node that every agent runs on.
const oldestNode = 22

// FindNode returns the Node the agents run on: the user's own where it is new enough, and else the
// copy PMT downloaded.
func (s *Service) FindNode() Node {
	var node Node
	if systemPath, ok := program.Find("node", nil); ok {
		node.SystemVersion = s.readProgramVersion(systemPath)
		major, _, _ := strings.Cut(node.SystemVersion, ".")
		number, err := strconv.Atoi(major)
		npmPath, hasNPM := findNPM(systemPath)
		if err == nil && number >= oldestNode && hasNPM {
			node.Path, node.Version, node.npmPath = systemPath, node.SystemVersion, npmPath

			return node
		}
	}

	if own, ok := s.findInstall(nodeID); ok {
		node.Path, node.Version, node.IsOwn = own.resolveProgram(), own.Version, true
		node.npmPath, _ = findNPM(node.Path)
	}

	return node
}

// readProgramVersion returns the version a program says it has, and "" where it does not run.
func (s *Service) readProgramVersion(path string) string {
	output, err := program.Run(s.app.Context(), program.Program{Path: path, Args: []string{"--version"}})
	if err != nil {
		return ""
	}

	return strings.TrimPrefix(strings.TrimSpace(string(output)), "v")
}

// findNPM returns the path of the npm that came with a Node, and whether one did. A path that is a
// link may have it beside the program it leads to.
func findNPM(nodePath string) (string, bool) {
	paths := []string{nodePath}
	if target, err := filepath.EvalSymlinks(nodePath); err == nil {
		paths = append(paths, target)
	}

	system := describeSystem()
	for _, folder := range paths {
		for range strings.Count(system.nodePath, "/") + 1 {
			folder = filepath.Dir(folder)
		}
		if npmPath := files.Join(folder, system.npmPath); files.IsFile(npmPath) {
			return npmPath, true
		}
	}

	return "", false
}

// systemNames are what this system is called, and where an archive of Node for it has its programs.
type systemNames struct {
	registryKey string // the registry of agents'
	nodeArchive string // with Node's version at %s

	// nodePath and npmPath are relative paths from Node's folder.
	nodePath string
	npmPath  string
}

// InstallNode downloads the newest long-term version of Node for PMT alone, as a job. It needs no
// rights over the computer, and replaces the copy PMT has.
func (s *Service) InstallNode() error {
	const address = "https://nodejs.org/dist/"

	return s.install(nodeID, "Node", func(ctx context.Context, folder string, report progressReport) (agentInstall, error) {
		report("Asking nodejs.org for its versions", -1)

		answer, err := s.client.Fetch(ctx, address+"index.json", nil)
		if err != nil {
			return agentInstall{}, err
		}

		type nodeVersion struct {
			Version string
			LTS     any // false, or the name of the long-term line it is of
		}
		var versions []nodeVersion // the newest first
		if err := json.Unmarshal(answer, &versions); err != nil {
			return agentInstall{}, err
		}

		position := slices.IndexFunc(versions, func(version nodeVersion) bool { return version.LTS != false })
		if position < 0 {
			return agentInstall{}, errors.New("nodejs.org lists no long-term version")
		}

		version := versions[position].Version
		archive := fmt.Sprintf(describeSystem().nodeArchive, version)
		sums, err := s.client.Fetch(ctx, address+version+"/SHASUMS256.txt", nil)
		if err != nil {
			return agentInstall{}, err
		}

		sum, ok := findSum(string(sums), archive)
		if !ok {
			return agentInstall{}, fmt.Errorf("nodejs.org gives no sum for %s", archive)
		}

		content, err := s.client.FetchVerified(ctx, address+version+"/"+archive, sum, func(percent int) {
			report("Downloading Node "+version, percent)
		})
		if err != nil {
			return agentInstall{}, err
		}

		installed := agentInstall{Version: strings.TrimPrefix(version, "v"), Program: describeSystem().nodePath}

		return installed, unpack(archive, content, folder)
	})
}

// findSum returns the sum of a file in a list of them, where each line is a sum and a name.
func findSum(sums, name string) (string, bool) {
	for line := range strings.Lines(sums) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == name {
			return fields[0], true
		}
	}

	return "", false
}

// unpack writes what an archive holds into a folder. A file of any other name is the program
// itself, and is written there as it is.
func unpack(name string, content []byte, folder string) error {
	switch {
	case strings.HasSuffix(name, ".zip"):
		archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			return err
		}

		return files.Unzip(archive, folder)

	case strings.HasSuffix(name, ".tar.gz"):
		return files.Untar(content, folder)
	}

	return files.WriteContent(filepath.Join(folder, name), content)
}

// InstallOptions say how InstallAgent installs an agent.
type InstallOptions struct {
	// WithOwnProgram is whether the agent gets a program of its own though the user has one, as
	// for one that does not start on the user's.
	WithOwnProgram bool `json:"withOwnProgram"`
}

// InstallAgent installs the newest version of an agent, as a job, or has PMT use the program the
// user has where that is the agent itself. What PMT had of it is deleted once no session uses it.
func (s *Service) InstallAgent(id string, options InstallOptions) error {
	agent, err := lookupOffered(id)
	if err != nil {
		return err
	}

	return s.install(id, agent.Name, func(ctx context.Context, folder string, report progressReport) (agentInstall, error) {
		report("Asking for the newest version", -1)

		// An answer PMT kept does where the server cannot be asked.
		answer, err := s.client.FetchKept(ctx, resolveNewestAddress(agent), newestMaxAge)
		if answer.FetchedAt.IsZero() {
			return agentInstall{}, err
		}
		newest, err := parseNewest(agent, answer.Content)
		if err != nil {
			return agentInstall{}, err
		}

		userPath, hasUserProgram := findUserProgram(agent)
		installed := agentInstall{
			Version: newest.version, Arguments: newest.arguments,
			UsesUserProgram: hasUserProgram && !options.WithOwnProgram,
		}

		switch {
		case agent.NeedsNode:
			report("Installing "+newest.version+" with npm", -1)
			installed.Program, err = s.installPackage(ctx, agent, newest.packageName, folder, installed.UsesUserProgram)

		case installed.UsesUserProgram:
			installed.Version = s.readProgramVersion(userPath)

		default:
			var content []byte
			content, err = s.client.FetchVerified(ctx, newest.archive, newest.sum, func(percent int) {
				report("Downloading "+newest.version, percent)
			})
			if err == nil {
				installed.Program, err = newest.program, unpack(path.Base(newest.archive), content, folder)
			}
		}

		return installed, err
	})
}

// installPackage installs a package with npm into a folder, and returns the relative path of its
// script. A package PMT uses for that script alone, or that is given the user's program, comes
// without its optional parts, which are programs.
func (s *Service) installPackage(
	ctx context.Context, agent *OfferedAgent, name, folder string, usesUserProgram bool,
) (string, error) {
	node := s.FindNode()
	if node.Path == "" {
		return "", fmt.Errorf("%s needs Node %d or newer", agent.Name, oldestNode)
	}

	arguments := []string{node.npmPath, "install", "--prefix", folder, "--no-audit", "--no-fund"}
	if usesUserProgram || agent.npmPackage != "" {
		arguments = append(arguments, "--omit=optional")
	}

	output, err := program.Run(ctx, program.Program{
		Path: node.Path, Args: append(arguments, name), Variables: []string{describePath(node)},
	})
	if err != nil {
		return "", fmt.Errorf("npm could not install %s: %w\n%s", name, err, output)
	}

	return findScript(agent, folder)
}

// describePath returns the PATH that finds a Node first, as npm's own scripts look for it.
func describePath(node Node) string {
	return "PATH=" + filepath.Dir(node.Path) + string(filepath.ListSeparator) + os.Getenv("PATH")
}

// findScript returns the relative path of the script that starts the agent npm installed into a
// folder: the one PMT names, and else the one its package declares.
func findScript(agent *OfferedAgent, folder string) (string, error) {
	if agent.script != "" {
		return path.Join("node_modules", agent.npmPackage, agent.script), nil
	}

	var installed struct{ Dependencies map[string]string }
	if err := readJSON(filepath.Join(folder, "package.json"), &installed); err != nil {
		return "", err
	}

	packageFolder := path.Join("node_modules", strings.Join(slices.Collect(maps.Keys(installed.Dependencies)), ""))
	var declared struct{ Bin any }
	if err := readJSON(files.Join(folder, packageFolder+"/package.json"), &declared); err != nil {
		return "", err
	}

	// A package declares its one script as a path, or by its name.
	if scripts, ok := declared.Bin.(map[string]any); ok && len(scripts) == 1 {
		for _, script := range scripts {
			declared.Bin = script
		}
	}
	script, ok := declared.Bin.(string)
	if !ok {
		return "", fmt.Errorf("the package of %s declares no one script", agent.Name)
	}

	return path.Join(packageFolder, script), nil
}

func readJSON(path string, value any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	return json.Unmarshal(content, value)
}

// UninstallAgent deletes what PMT installed of an agent, and ends its tab completion in every app
// window. It is an error while a session with the agent is open.
func (s *Service) UninstallAgent(id string) error {
	agent, err := lookupOffered(id)
	if err != nil {
		return err
	}

	if err := s.beginInstall(id, agent.Name); err != nil {
		return err
	}
	defer s.endInstall(id)

	running := s.listRunning(id)
	if len(running) > 0 && agent.CompletesFor == "" {
		return fmt.Errorf("PMT cannot uninstall %s until you close the sessions with it", agent.Name)
	}
	for _, other := range running {
		other.process.Stop()
	}

	return os.RemoveAll(s.resolveInstalls(id))
}

// An agentInstall is what PMT installed of an agent, or of Node, in a folder of its own. It is kept
// there as install.json, which is written last, so a folder without one holds nothing whole.
type agentInstall struct {
	Version string `json:"version"`

	// Program is the relative path of what is started, and "" where that is the user's own program.
	Program string `json:"program"`

	// Arguments are those the registry of agents starts it with.
	Arguments []string `json:"arguments"`

	UsesUserProgram bool      `json:"usesUserProgram"`
	InstalledAt     time.Time `json:"installedAt"`

	folder string
}

func (i agentInstall) resolveProgram() string { return files.Join(i.folder, i.Program) }

const installFile = "install.json"

// resolveInstalls returns the folder that holds each agentInstall of an id.
func (s *Service) resolveInstalls(id string) string {
	return filepath.Join(s.folders.Cache, "agents", id)
}

// findInstall returns the newest agentInstall of an id, and whether there is one.
func (s *Service) findInstall(id string) (agentInstall, bool) {
	var newest agentInstall
	for _, folder := range listFolders(s.resolveInstalls(id)) {
		installed := agentInstall{folder: folder}
		err := readJSON(filepath.Join(folder, installFile), &installed)
		if err == nil && installed.InstalledAt.After(newest.InstalledAt) {
			newest = installed
		}
	}

	return newest, newest.folder != ""
}

// listFolders returns the paths of the folders right below one, which need not be there.
func listFolders(folder string) []string {
	children, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}

	var folders []string
	for _, child := range children {
		if child.IsDir() {
			folders = append(folders, filepath.Join(folder, child.Name()))
		}
	}

	return folders
}

// A progressReport is told what a job is at, and how many percent of that is done, or -1.
type progressReport func(description string, percent int)

// install runs an install as a job. The work fills a new folder and says what it put there, which
// is from then on what the id stands for. An install of the same id that runs already is an error,
// and one that is stopped leaves nothing and is none.
func (s *Service) install(
	id, name string, work func(ctx context.Context, folder string, report progressReport) (agentInstall, error),
) error {
	if err := s.beginInstall(id, name); err != nil {
		return err
	}
	defer s.endInstall(id)

	folder := filepath.Join(s.resolveInstalls(id), rand.Text())
	job := app.JobProgress{Title: "Installing " + name, CanStop: true}
	err := s.jobs.Run(s.app.Context(), job, func(ctx context.Context, report func(description string, percent int)) error {
		installed, err := work(ctx, folder, report)
		if err != nil {
			return err
		}
		if installed.Program != "" && !files.IsFile(files.Join(folder, installed.Program)) {
			return fmt.Errorf("what was installed of %s holds no %s", name, installed.Program)
		}

		installed.InstalledAt = time.Now()
		content, err := json.Marshal(installed)
		if err != nil {
			return err
		}

		return files.WriteContent(filepath.Join(folder, installFile), content)
	})
	if app.IsStopped(err) {
		return os.RemoveAll(folder)
	}
	if err != nil {
		return errors.Join(err, os.RemoveAll(folder))
	}

	for _, other := range listFolders(s.resolveInstalls(id)) {
		isRunning := slices.ContainsFunc(s.listRunning(id), func(running *runningAgent) bool {
			return running.installFolder == other
		})
		if other != folder && !isRunning {
			// One that cannot be deleted goes with the next install.
			_ = os.RemoveAll(other)
		}
	}

	return nil
}

// beginInstall has the caller alone install or uninstall an id until it calls endInstall.
func (s *Service) beginInstall(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.installing[id] {
		return fmt.Errorf("PMT is installing %s already", name)
	}
	s.installing[id] = true
	s.app.Event.Emit(EventAgentsChanged)

	return nil
}

func (s *Service) endInstall(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.installing, id)
	s.app.Event.Emit(EventAgentsChanged)
}

// A newestVersion is the newest version of an agent there is to install: a package of npm's, or a
// program to download.
type newestVersion struct {
	version     string
	description string

	packageName string // with its version

	archive string
	sum     string
	program string

	arguments []string
}

// newestMaxAge is how old what a server said of the newest versions may be.
const newestMaxAge = 24 * time.Hour

// resolveNewestAddress returns the address that tells the newest version of an agent: npm's own for
// a package PMT names, and else the registry's of every agent.
func resolveNewestAddress(agent *OfferedAgent) string {
	if agent.npmPackage != "" {
		return "https://registry.npmjs.org/" + agent.npmPackage + "/latest"
	}

	return "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"
}

// parseNewest returns the newest version of an agent that the answer of its address tells.
func parseNewest(agent *OfferedAgent, content []byte) (newestVersion, error) {
	if agent.npmPackage == "" {
		return findInRegistry(agent, content)
	}

	var latest struct{ Version, Description string }
	err := json.Unmarshal(content, &latest)

	return newestVersion{
		version: latest.Version, description: latest.Description, packageName: agent.npmPackage + "@" + latest.Version,
	}, err
}

// A registryAgent is an agent as the registry of the Agent Client Protocol lists it.
type registryAgent struct {
	ID           string
	Version      string
	Description  string
	Distribution struct {
		NPX *struct {
			Package string
			Args    []string
		}
		Binary map[string]struct {
			Archive string
			Cmd     string
			SHA256  string
			Args    []string
		}
	}
}

// findInRegistry returns the version the registry lists of an agent, for this system.
func findInRegistry(agent *OfferedAgent, content []byte) (newestVersion, error) {
	var registry struct{ Agents []registryAgent }
	if err := json.Unmarshal(content, &registry); err != nil {
		return newestVersion{}, err
	}

	for _, listed := range registry.Agents {
		if listed.ID != agent.ID {
			continue
		}

		newest := newestVersion{version: listed.Version, description: listed.Description}
		binary, hasBinary := listed.Distribution.Binary[describeSystem().registryKey]
		switch npx := listed.Distribution.NPX; {
		case agent.NeedsNode && npx != nil:
			newest.packageName, newest.arguments = npx.Package, npx.Args

			return newest, nil

		case !agent.NeedsNode && hasBinary:
			newest.archive, newest.sum, newest.arguments = binary.Archive, binary.SHA256, binary.Args
			newest.program = path.Clean(binary.Cmd)

			return newest, nil
		}
	}

	return newestVersion{}, fmt.Errorf("the registry of agents has no %s for this computer", agent.Name)
}
