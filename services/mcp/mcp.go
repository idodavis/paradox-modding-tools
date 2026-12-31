// Package mcp is PMT's MCP tool server for coding agents.
//
// It serves PMT's read-only and preview-gated tools, server instructions and starter tool prompts
// over loopback HTTP at /mcp, and gives the frontend the server's address and access token
// ([Service.ResolveAccess], [Service.CreateAccessToken]), the starter tool prompts and tool list
// ([Service.ListToolPrompts], [Service.ListTools]), and view registration ([Service.SetView],
// [Service.SetPages]). When an agent calls show, the service validates the whole request and emits
// [EventShow] for the main app window to navigate. A new access token emits
// [EventAccessTokenCreated].
//
// Requests without the access token or carrying a cross-origin browser header are refused. Write
// tools mutate only writable workspace files without unsaved editor buffers, returning a
// [WritePreview] first and applying the change once when called again with that preview's access
// token. If another program already holds the configured port on startup, the error is logged and
// the server stays off until the next start.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/almanac"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/health"
	"paradox-modding-tools/services/patchcenter"
	"paradox-modding-tools/services/publish"
	"paradox-modding-tools/services/search"
	"paradox-modding-tools/services/terminal"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

// ServerName is the name PMT's MCP server registers under in an agent session.
const ServerName = "pmt"

// EventAccessTokenCreated is sent when a new access token has replaced the one before it. It
// carries no data.
const EventAccessTokenCreated = "mcp:access-token-created"

const (
	accessTokenFile     = "mcp-token"
	settingPort         = "agents.port"
	variableURL         = "PMT_MCP_URL"
	variableAccessToken = "PMT_MCP_TOKEN"
)

const instructions = `PMT (Paradox Modding Tools) is the user's tool for modding Crusader Kings III, Victoria 3 and ` +
	`Europa Universalis V. Their workspace is open in it: one game install and the mods loaded with it. PMT's tools ` +
	`answer from PMT's own reading of the game's script, the one behind Code and Health. Find a key with them and ` +
	`never invent one; judge a file with diagnose before calling a change done; write only in the workspace's mods ` +
	`and in the folders the user added beside them. ` +
	`For a game update or its patch notes, read list_patches and read_patch, not the web.

Working rules:
- Keys: definition, references, find_symbols and complete say what exists and where. A key they cannot find does ` +
	`not exist in this workspace.
- Diagnostics: diagnose a file, or your own text before you write it, and fix the diagnostics you brought in.
- Game updates: PMT holds what each game version changed. Use it, not the web, when the user asks about a patch or ` +
	`an update, wants the latest changes, or wants a mod brought up to date. list_patches lists the versions, ` +
	`newest first, so its first row is the latest PMT knows. read_patch gives what one changed for modders: the ` +
	`Modding Co-op's notes, renamed and removed keys, changed game files. read_page reads that version's patch ` +
	`notes from the wiki.
- Updating a mod after a patch: build_report with the mod's id lists the keys it refers to that a patch removed or ` +
	`renamed and the game files it replaces that a patch changed. read_patch says what replaced each. Fix them, ` +
	`then diagnose.
- Writing: only the user's own mods and folders change; the game's files and external mods are read-only. ` +
	`rename, apply_edit, write_scaffold, override, fix, format and write_listing answer with a ` +
	`preview and an accessToken, and change the files when called again with that accessToken. A file with unsaved ` +
	`editor changes is left alone.
- Your own files: keep the scripts, plans and notes you write in the folder you started in, the workspace's ` +
	`agent folder, never in a mod, where the game would load them.
- A mod's own instructions: a mod or a folder may keep an AGENTS.md or CLAUDE.md of its own. Read it before you ` +
	`change anything there.
- The user's own: saving the editor's text, uploading to Steam and Settings. Never do these for them.
- Showing: show brings a file, a page or a Wiki lookup to the front in PMT; describe_view says what the user has in ` +
	`front of them.
- Before overriding or adding a definition, read_guide rules says which copy the game keeps; read_guide workspace ` +
	`says whether the user is new to modding.

Call read_guide for PMT's pages and their controls, how to make a change with PMT, and the open workspace's mods and ` +
	`folders.`

// Service serves PMT's MCP tools over loopback HTTP and bridges view state with the app windows.
type Service struct {
	Workspace   *workspace.Service
	Editor      *editor.Service
	Health      *health.Service
	Almanac     *almanac.Service
	Wiki        *wiki.Service
	PatchCenter *patchcenter.Service
	Visual      *visual.Service
	Search      *search.Service
	Publish     *publish.Service

	// Build is PMT's release version.
	Build string

	server *http.Server

	mu          sync.Mutex
	accessToken string
	view        View
	pages       []Page
	pending     map[string]func() (any, error)
}

// ToolPrompt is one starter prompt PMT offers an agent for the open page or chip.
type ToolPrompt struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Text  string `json:"text"`

	// Chip is file, page, mod or event.
	Chip string `json:"chip"`

	// Pages lists the page ids offering this prompt, or empty for every page.
	Pages []string `json:"pages"`

	// Edits reports whether the prompt asks the agent to edit the attached file.
	Edits bool `json:"edits"`
}

// Tool describes one MCP tool exposed by PMT's server.
type Tool struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	ReadOnly bool   `json:"readOnly"`
}

// Access holds the loopback URL and bearer access token an agent uses to reach PMT's MCP server.
type Access struct {
	URL         string `json:"url"`
	AccessToken string `json:"accessToken"`
}

// ToolPrompts lists the starter prompts offered in the agent pane and over MCP.
var ToolPrompts = []ToolPrompt{
	{
		Name:  "fix-problems",
		Title: "Fix this file's problems",
		Chip:  "file",
		Edits: true,
		Text: "Fix the diagnostics of the file I have open in PMT: the attached file, or the one describe_view " +
			"names. List them with diagnose, change only what each one needs, and diagnose the file again before " +
			"you finish.",
	},
	{
		Name:  "explain-file",
		Title: "Explain this file",
		Chip:  "file",
		Text: "Explain the file I have open in PMT: the attached file, or the one describe_view names. Go through " +
			"it definition by definition and say what each one does, in the game's own words. Use hover and definition for " +
			"each key you explain.",
	},
	{
		Name:  "explain-page",
		Title: "Explain this page",
		Chip:  "page",
		Text: "Explain the PMT page I have in front of me: what it shows here and what its controls do. " +
			"describe_view says which page and what it shows, and read_guide's pages topic describes each page.",
	},
	{
		Name:  "localize",
		Title: "Write the missing localization",
		Chip:  "mod",
		Pages: []string{"code", "health"},
		Text: "Write the localization my mod is missing: the attached mod, or the one describe_view names. " +
			"build_report's language-coverage, unknown-localization-key and missing-title-localization " +
			"diagnostics say which keys and languages lack text. " +
			"Write the text in the mod's own localization files, then diagnose them.",
	},
	{
		Name:  "update-mod",
		Title: "Update my mods for the latest patch",
		Chip:  "mod",
		Pages: []string{"code", "health", "patch-center"},
		Text: "Bring my mods up to date with the game's latest patch: the mod of the attached file, else every mod " +
			"of mine in the workspace. build_report's patch diagnostics list the keys a mod refers to that a patch " +
			"removed or renamed, and the game files it replaces that a patch changed. list_patches and read_patch " +
			"say what each version changed and what replaced a key. Fix each one in the mod, diagnose the files " +
			"you changed, and tell me what you could not settle.",
	},
	{
		Name:  "review-changes",
		Title: "Review my changes",
		Chip:  "mod",
		Pages: []string{"code", "health"},
		Text: "Review the changes I have not committed yet: in the mod of the attached file, else in every mod of " +
			"mine in the workspace. Read them with git diff and git status in the mod's folder. Check each changed " +
			"file with diagnose, and read build_report's diagnostics about those files. Tell me what is wrong and " +
			"what could break in the game, the most serious first, and change no file.",
	},
	{
		Name:  "trace-event",
		Title: "Why does this event fire?",
		Chip:  "event",
		Text: "Why does this event fire? Take the attached event, or the one describe_view names. Ask Almanac what " +
			"fires it with build_canvas, follow it back to where it starts, and tell me in plain words. show can " +
			"open it in Almanac for me.",
	},
}

// ServiceStartup loads or creates the MCP access token and starts the loopback HTTP listener.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	content, err := os.ReadFile(filepath.Join(s.Workspace.Config.Folders.App, accessTokenFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		_, err = s.CreateAccessToken()

	case err == nil:
		s.setAccessToken(strings.TrimSpace(string(content)))
	}

	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", s.readAddress())
	if err != nil {
		application.Get().Logger.Error("PMT's tools for coding agents are off", "error", err)

		return nil
	}

	s.server = &http.Server{Handler: s.newHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.server.Serve(listener) }()

	return nil
}

// ServiceShutdown closes the loopback HTTP listener if it is running.
func (s *Service) ServiceShutdown() error {
	if s.server == nil {
		return nil
	}

	return s.server.Close()
}

// CreateAccessToken generates, saves and activates a new MCP bearer access token.
func (s *Service) CreateAccessToken() (string, error) {
	accessToken := rand.Text()
	target := filepath.Join(s.Workspace.Config.Folders.App, accessTokenFile)
	if err := files.WriteAtomic(target, []byte(accessToken+"\n")); err != nil {
		return "", err
	}

	s.setAccessToken(accessToken)
	application.Get().Event.Emit(EventAccessTokenCreated)

	return accessToken, nil
}

// ResolveAccess returns the loopback URL and current access token for PMT's MCP server.
func (s *Service) ResolveAccess() Access {
	return Access{URL: s.readURL(), AccessToken: s.readAccessToken()}
}

// ListToolPrompts returns the starter tool prompts offered to coding agents.
func (s *Service) ListToolPrompts() []ToolPrompt {
	return ToolPrompts
}

// ListTools returns PMT's registered MCP tools and whether each is read-only.
func (s *Service) ListTools() ([]Tool, error) {
	ctx := context.Background()
	serverEnd, clientEnd := sdk.NewInMemoryTransports()

	serverSession, err := s.newServer().Connect(ctx, serverEnd, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = serverSession.Close() }()

	client := sdk.NewClient(&sdk.Implementation{Name: ServerName}, nil)
	clientSession, err := client.Connect(ctx, clientEnd, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = clientSession.Close() }()

	var tools []Tool
	for tool, err := range clientSession.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}

		tools = append(tools, Tool{
			Name:     tool.Name,
			Title:    tool.Title,
			ReadOnly: tool.Annotations != nil && tool.Annotations.ReadOnlyHint,
		})
	}

	return tools, nil
}

// ShellVariables returns the environment variables giving terminal shells PMT's MCP URL and access
// token.
//
//wails:ignore
func (s *Service) ShellVariables() []terminal.ShellVariable {
	return []terminal.ShellVariable{
		{
			Name:  variableURL,
			Value: s.readURL(),
			Help:  "The address of PMT's tools, for an agent run in the shell",
		},
		{
			Name:  variableAccessToken,
			Value: s.readAccessToken(),
			Help:  "The access token those tools ask for",
		},
	}
}

func (s *Service) setAccessToken(accessToken string) {
	s.mu.Lock()
	s.accessToken = accessToken
	s.mu.Unlock()

	_ = os.Setenv(variableURL, s.readURL())
	_ = os.Setenv(variableAccessToken, accessToken)
}

func (s *Service) readAccessToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.accessToken
}

func (s *Service) readURL() string {
	return "http://" + s.readAddress() + "/mcp"
}

func (s *Service) readAddress() string {
	port, _ := s.Workspace.Config.LookupSetting("", settingPort)

	return net.JoinHostPort("127.0.0.1", port)
}

func (s *Service) newHandler() http.Handler {
	server := s.newServer()
	streamable := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true},
	)
	gate := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		bearer := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(bearer), []byte(s.readAccessToken())) != 1 {
			http.Error(writer, "PMT's access token is missing or wrong", http.StatusUnauthorized)

			return
		}

		streamable.ServeHTTP(writer, request)
	})

	mux := http.NewServeMux()
	mux.Handle("/mcp", http.NewCrossOriginProtection().Handler(gate))

	return mux
}

func (s *Service) newServer() *sdk.Server {
	server := sdk.NewServer(
		&sdk.Implementation{Name: ServerName, Title: "Paradox Modding Tools", Version: s.Build},
		&sdk.ServerOptions{Instructions: instructions},
	)
	s.addEditorTools(server)
	s.addPageTools(server)
	s.addReferenceTools(server)
	s.addAppTools(server)
	s.addGameTools(server)
	s.addChangeTools(server)

	for _, toolPrompt := range ToolPrompts {
		promptText := toolPrompt.Text
		server.AddPrompt(
			&sdk.Prompt{Name: toolPrompt.Name, Title: toolPrompt.Title},
			func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{
					{Role: "user", Content: &sdk.TextContent{Text: promptText}},
				}}, nil
			},
		)
	}

	return server
}
