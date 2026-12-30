// Package agent starts and manages the coding agents PMT chats with and the language server that
// answers tab completion in Code.
//
// It gives the frontend the list of offered agents and their installed status
// ([Service.ListAgents]), Node runtime detection and installation ([Service.DescribeNode],
// [Service.InstallNode]), npm-based agent installation and removal ([Service.InstallAgent],
// [Service.UninstallAgent]), and the list of workspace agent files and skill folders each agent
// follows ([Service.ListAgentFiles]). Go holds none of the Agent Client Protocol: each app window
// opens the Wails stream "agent", receives a [Start] message naming the working folders and
// session metadata, and then pipes JSON-RPC lines directly to and from the running agent process.
//
// Starting or finishing an agent install emits [EventChanged] with the agent's id. Agent stderr
// lines are logged to PMT's log since no call waits for them. The service never mutates mod files
// itself.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/mod/semver"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/mcp"
	"paradox-modding-tools/services/workspace"
)

// EventChanged is sent when an agent's npm install starts or finishes. It carries the agent's id.
const EventChanged = "agent:changed"

const (
	nodeURL       = "https://nodejs.org/dist/"
	registryURL   = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"
	npmURL        = "https://registry.npmjs.org/"
	minNode       = "22"
	fetchTimeout  = 5 * time.Minute
	installLimit  = 10 * time.Minute
	versionLimit  = 10 * time.Second
	registryFresh = 24 * time.Hour
)

var (
	skillSkeleton = app.Skeleton{
		Label:  "skill",
		Path:   ".agents/skills/%s/SKILL.md",
		Text:   "---\nname: %s\ndescription: \n---\n\n",
		InMods: true,
	}

	offeredAgents = []app.Agent{
		{
			ID:         "claude-acp",
			Name:       "Claude",
			Guards:     true,
			ShellRules: true,
			Steers:     true,
			Bypasses:   []string{"bypassPermissions"},
			Register:   `claude mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
			Skeletons: []app.Skeleton{
				skillSkeleton,
				{
					Label: "command",
					Path:  ".claude/commands/%s.md",
					Text:  "---\ndescription: \n---\n\n",
				},
				{
					Label: "subagent",
					Path:  ".claude/agents/%s.md",
					Text:  "---\nname: %s\ndescription: \n---\n\n",
				},
			},
		},
		{
			ID:              "github-copilot-cli",
			Name:            "GitHub Copilot",
			Guards:          true,
			Args:            []string{"--allow-all-mcp-server-instructions"},
			FolderArg:       "--add-dir",
			DenyArg:         "--deny-tool=write(%s/**)",
			Env:             []string{"COPILOT_SKILLS_DIRS={skills}"},
			Register:        `copilot mcp add --transport http pmt {url} --header "Authorization: Bearer {token}"`,
			Skeletons:       []app.Skeleton{skillSkeleton},
			MissingFeatures: []string{"subagents", "background commands", "copies of a session", "session titles"},
			Bypasses: []string{
				"https://agentclientprotocol.com/protocol/session-modes#autopilot",
				"allow_all=on",
			},
			HomePlanFolder: ".copilot/session-state",
		},
		{
			ID:         "copilot-language-server",
			Name:       "GitHub Copilot",
			Chat:       "github-copilot-cli",
			Completion: true,
			Package:    "@github/copilot-language-server",
			Script:     "dist/language-server.js",
			Args:       []string{"--acp"},
			Env:        []string{"GITHUB_COPILOT_ACP_USE_CLI=0"},
		},
		{
			ID:              "codex-acp",
			Name:            "Codex",
			Steers:          true,
			StartMode:       "workspace-write",
			Bypasses:        []string{"agent", "agent-full-access"},
			Register:        "[mcp_servers.pmt]\nurl = \"{url}\"\nhttp_headers = { Authorization = \"Bearer {token}\" }",
			Skeletons:       []app.Skeleton{skillSkeleton},
			MissingFeatures: []string{"background commands"},
		},
	}
)

func init() {
	application.RegisterEvent[string](EventChanged)
}

// Service lists, installs and starts the coding agents and tab-completion server.
type Service struct {
	Workspace *workspace.Service
	MCP       *mcp.Service
	Fetch     *fetch.Client

	installs sync.Map
	programs sync.Map
}

// Agent is one offered agent with its registry metadata, installed version and launch command.
type Agent struct {
	app.Agent

	Version string `json:"version"`

	// Installed is "" when no version of the agent is installed.
	Installed string `json:"installed"`

	Description string `json:"description"`

	// Installing is the zero time when no install of the agent is running.
	Installing time.Time `json:"installing"`
}

// Node describes the Node runtime PMT's agents run on and any system Node found on PATH.
type Node struct {
	// Path is "" when neither the system nor PMT's cache has Node 22 or newer.
	Path string `json:"path"`

	// Own reports whether Path is the copy PMT downloaded into its cache folder.
	Own bool `json:"own"`

	// System is "" when the system has no runnable Node on PATH.
	System string `json:"system"`
}

type acpRegistry struct {
	Agents []registryAgent `json:"agents"`
}

type registryAgent struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	Description  string `json:"description"`
	Distribution struct {
		Npx *registryProgram `json:"npx"`
	} `json:"distribution"`
}

type registryProgram struct {
	Package string   `json:"package"`
	Args    []string `json:"args"`
}

type nodeIndexEntry struct {
	Version string `json:"version"`
	LTS     any    `json:"lts"`
}

// ListAgents returns the coding agents PMT offers with their registry and install status.
func (s *Service) ListAgents() []Agent {
	listing, _ := s.loadRegistry()
	node := s.DescribeNode()
	access := s.MCP.ResolveAccess()
	replacer := strings.NewReplacer("{url}", access.URL, "{token}", access.AccessToken)

	listed := make([]Agent, 0, len(offeredAgents))
	for _, row := range offeredAgents {
		row.Register = replacer.Replace(row.Register)
		profile, _ := s.loadProfile(row, listing)
		listed = append(listed, s.makeOffer(row, profile, node))
	}

	return listed
}

// DescribeNode returns the Node runtime PMT's agents use and any system Node version on PATH.
func (s *Service) DescribeNode() Node {
	var node Node
	if path, err := exec.LookPath("node"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), versionLimit)
		defer cancel()

		output, runErr := program.Run(ctx, program.Program{
			Path: path,
			Args: []string{"--version"},
		})
		if runErr == nil {
			node.System = strings.TrimPrefix(strings.TrimSpace(string(output)), "v")
		}

		if node.System != "" && semver.Compare("v"+node.System, "v"+minNode) >= 0 {
			node.Path = path

			return node
		}
	}

	own := ownNodePath(filepath.Join(s.resolveAgentsFolder(), "node"))
	if files.IsFile(own) {
		node.Path, node.Own = own, true
	}

	return node
}

// InstallNode downloads, SHA-256-verifies and unpacks the newest LTS Node runtime into PMT's cache.
func (s *Service) InstallNode() error {
	listing, err := s.fetchBytes(nodeURL + "index.json")
	if err != nil {
		return err
	}

	var entries []nodeIndexEntry
	if err := json.Unmarshal(listing, &entries); err != nil {
		return err
	}

	pos := slices.IndexFunc(entries, func(entry nodeIndexEntry) bool {
		return entry.LTS != false
	})
	if pos < 0 {
		return errors.New("nodejs.org lists no long-term Node version")
	}

	newest := entries[pos].Version
	asset := nodeArchiveAsset(newest)
	archive, err := s.fetchBytes(nodeURL + newest + "/" + asset)
	if err != nil {
		return err
	}

	sums, err := s.fetchBytes(nodeURL + newest + "/SHASUMS256.txt")
	if err != nil {
		return err
	}

	if err := verifyNodeSum(sums, asset, archive); err != nil {
		return err
	}

	dir := filepath.Join(s.resolveAgentsFolder(), "node")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}

	return unpackNodeArchive(archive, dir)
}

// InstallAgent installs an offered agent via npm on the active Node runtime and removes older
// installed versions.
func (s *Service) InstallAgent(id string) error {
	pos := slices.IndexFunc(offeredAgents, func(row app.Agent) bool { return row.ID == id })
	if pos < 0 {
		return fmt.Errorf("PMT offers no agent %s", id)
	}

	row := offeredAgents[pos]
	listing, listErr := s.loadRegistry()
	profile, err := s.loadProfile(row, listing)
	if err != nil {
		return errors.Join(listErr, err)
	}

	node := s.DescribeNode()
	if node.Path == "" {
		return fmt.Errorf("the agents need Node %s or newer", minNode)
	}

	// Concurrent npm installs in one folder corrupt each other's files.
	if _, isRunning := s.installs.LoadOrStore(id, time.Now()); isRunning {
		return fmt.Errorf("npm is installing %s already", profile.Distribution.Npx.Package)
	}

	application.Get().Event.Emit(EventChanged, id)
	defer func() {
		s.installs.Delete(id)
		application.Get().Event.Emit(EventChanged, id)
	}()

	dir := filepath.Join(s.resolveAgentsFolder(), id+"@"+profile.Version)
	npmCLI := filepath.Join(npmModulesFolder(node.Path), "npm", "bin", "npm-cli.js")
	npmArgs := []string{npmCLI, "install", "--prefix", dir, "--no-audit", "--no-fund"}
	if row.Package != "" {
		npmArgs = append(npmArgs, "--omit=optional")
	}

	ctx, cancel := context.WithTimeout(context.Background(), installLimit)
	defer cancel()

	output, err := program.Run(ctx, program.Program{
		Path:      node.Path,
		Args:      append(npmArgs, profile.Distribution.Npx.Package),
		Variables: []string{pathVariable(filepath.Dir(node.Path))},
	})
	if err != nil {
		return fmt.Errorf(
			"npm could not install %s\n%w\n%s",
			profile.Distribution.Npx.Package, err, output,
		)
	}

	// Versions still held open by a running session wait for the next install or uninstall.
	_ = s.removeVersions(id, dir)

	return nil
}

// UninstallAgent removes every installed version of id, stopping tab-completion processes first and
// refusing while a chat session with id is running.
func (s *Service) UninstallAgent(id string) error {
	found := slices.ContainsFunc(offeredAgents, func(row app.Agent) bool { return row.ID == id })
	if !found {
		return fmt.Errorf("PMT offers no agent %s", id)
	}

	if _, isRunning := s.installs.Load(id); isRunning {
		return fmt.Errorf("npm is installing %s", id)
	}

	running := s.listPrograms(id)
	if len(running) > 0 && !running[0].agent.Completion {
		return fmt.Errorf(
			"PMT cannot uninstall %s until you close the sessions with it",
			running[0].agent.Name,
		)
	}

	for _, proc := range running {
		proc.process.Stop()
	}
	defer application.Get().Event.Emit(EventChanged, id)

	return s.removeVersions(id, "")
}

func (s *Service) fetchClient() *fetch.Client {
	if s.Fetch != nil {
		return s.Fetch
	}

	return fetch.New("")
}

func (s *Service) fetchBytes(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()

	return s.fetchClient().Fetch(ctx, url, nil)
}

func (s *Service) makeOffer(row app.Agent, profile registryAgent, node Node) Agent {
	agent := Agent{Agent: row, Version: profile.Version, Description: profile.Description}
	var script string
	agent.Installed, script = s.findInstalled(row)

	started, _ := s.installs.Load(row.ID)
	agent.Installing, _ = started.(time.Time)

	if script != "" && node.Path != "" {
		agent.Program = node.Path
		agent.Args = append([]string{script}, row.Args...)
		if npx := profile.Distribution.Npx; npx != nil {
			agent.Args = append(agent.Args, npx.Args...)
		}
	}

	return agent
}

func (s *Service) removeVersions(id, kept string) error {
	dirs, _ := filepath.Glob(filepath.Join(s.resolveAgentsFolder(), id+"@*"))
	var failure error
	for _, dir := range dirs {
		if dir != kept {
			failure = errors.Join(failure, os.RemoveAll(dir))
		}
	}

	return failure
}

func (s *Service) findAgent(id string, node Node) (Agent, error) {
	pos := slices.IndexFunc(offeredAgents, func(row app.Agent) bool { return row.ID == id })
	if pos < 0 {
		return Agent{}, fmt.Errorf("PMT has no agent %s", id)
	}

	var profile registryAgent
	if offeredAgents[pos].Package == "" {
		saved, _ := app.ReadJSON[acpRegistry](s.resolveRegistryPath())
		profile, _ = s.loadProfile(offeredAgents[pos], saved)
	}

	agent := s.makeOffer(offeredAgents[pos], profile, node)
	switch {
	case agent.Program != "":
		return agent, nil

	case agent.Installed == "":
		return Agent{}, fmt.Errorf("%s is not installed", agent.Name)
	}

	return Agent{}, fmt.Errorf("%s needs Node %s or newer", agent.Name, minNode)
}

func (s *Service) loadRegistry() (acpRegistry, error) {
	var listing acpRegistry
	content, err := s.loadCachedURL(s.resolveRegistryPath(), registryURL, "the ACP registry")
	if err != nil {
		return listing, err
	}

	return listing, json.Unmarshal(content, &listing)
}

func (s *Service) loadProfile(row app.Agent, listing acpRegistry) (registryAgent, error) {
	if row.Package == "" {
		pos := slices.IndexFunc(listing.Agents, func(entry registryAgent) bool {
			return entry.ID == row.ID
		})
		if pos < 0 || listing.Agents[pos].Distribution.Npx == nil {
			return registryAgent{}, fmt.Errorf(
				"the registry has no agent %s that runs on Node", row.ID,
			)
		}

		return listing.Agents[pos], nil
	}

	cachePath := filepath.Join(s.resolveAgentsFolder(), row.ID+".json")
	content, err := s.loadCachedURL(cachePath, npmURL+row.Package+"/latest", "npm")
	if err != nil {
		return registryAgent{}, err
	}

	var profile registryAgent
	if err := json.Unmarshal(content, &profile); err != nil {
		return registryAgent{}, err
	}

	profile.Distribution.Npx = &registryProgram{Package: row.Package + "@" + profile.Version}

	return profile, nil
}

func (s *Service) loadCachedURL(path, url, label string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if info, statErr := os.Stat(path); statErr != nil || time.Since(info.ModTime()) > registryFresh {
		if fetched, fetchErr := s.fetchBytes(url); fetchErr == nil {
			content, err = fetched, files.WriteAtomic(path, fetched)
		}
	}

	if len(content) == 0 {
		return nil, errors.Join(err, fmt.Errorf("%s could not be fetched", label))
	}

	return content, nil
}

func (s *Service) resolveRegistryPath() string {
	return filepath.Join(s.resolveAgentsFolder(), "registry.json")
}

func (s *Service) findInstalled(row app.Agent) (version, script string) {
	matches, _ := filepath.Glob(filepath.Join(s.resolveAgentsFolder(), row.ID+"@*"))
	for _, match := range matches {
		entryScript, err := findAgentScript(match, row)
		if err != nil {
			continue
		}

		_, foundVersion, _ := strings.Cut(filepath.Base(match), "@")
		if version == "" || semver.Compare("v"+foundVersion, "v"+version) > 0 {
			version, script = foundVersion, entryScript
		}
	}

	return version, script
}

func (s *Service) resolveAgentsFolder() string {
	return filepath.Join(s.Workspace.Config.Folders.Cache, "agents")
}

func findAgentScript(dir string, row app.Agent) (string, error) {
	if row.Script != "" {
		script := filepath.Join(
			dir, "node_modules", filepath.FromSlash(row.Package), filepath.FromSlash(row.Script),
		)
		if !files.IsFile(script) {
			return "", fmt.Errorf("%s holds no %s", dir, row.Script)
		}

		return script, nil
	}

	installed, err := app.ReadJSON[struct {
		Dependencies map[string]string `json:"dependencies"`
	}](filepath.Join(dir, "package.json"))
	if err != nil || len(installed.Dependencies) != 1 {
		return "", errors.Join(err, fmt.Errorf("%s holds no single agent package", dir))
	}

	pkgName := slices.Collect(maps.Keys(installed.Dependencies))[0]
	packageFolder := filepath.Join(dir, "node_modules", pkgName)
	declared, err := app.ReadJSON[struct {
		Bin json.RawMessage `json:"bin"`
	}](filepath.Join(packageFolder, "package.json"))
	if err != nil {
		return "", err
	}

	var script string
	var scripts map[string]string
	if json.Unmarshal(declared.Bin, &script) != nil &&
		json.Unmarshal(declared.Bin, &scripts) == nil && len(scripts) == 1 {
		script = slices.Collect(maps.Values(scripts))[0]
	}

	if script == "" {
		return "", fmt.Errorf("the package in %s declares no single program", packageFolder)
	}

	return filepath.Join(packageFolder, filepath.FromSlash(script)), nil
}

func verifyNodeSum(sums []byte, asset string, archive []byte) error {
	digest := sha256.Sum256(archive)
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[1] == asset {
			if fields[0] != hex.EncodeToString(digest[:]) {
				return fmt.Errorf(
					"%s does not match the sum nodejs.org publishes for it", asset,
				)
			}

			return nil
		}
	}

	return fmt.Errorf("nodejs.org publishes no sum for %s", asset)
}
