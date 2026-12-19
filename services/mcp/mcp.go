// Package mcp is the server that gives coding agents PMT's tools, by the Model Context Protocol.
//
// [Service.DescribeServer] gives the agent pane the address and the token it hands each session,
// and Settings the same with the text that registers PMT with an agent the user runs outside it.
// [Service.CreateToken] makes another token. Settings lists the tools by [Service.ListTools].
// The pages offer the prompts of [Service.ListPrompts], and [Service.BuildPrompt] gives the text of
// one.
//
// The main window sends the pages by [Service.SetPages] as it starts, and each app window what it
// shows by [Service.SetView], so that an agent can ask what the user is looking at. What an agent
// asks PMT to show reaches its app window by the app's own event.
//
// A tool holds no logic: it asks the package that answers the same question for a page, and answers
// in words. A name that is not there is an error that says where a right one comes from, never an
// empty answer that reads as "none". A tool that changes files says what it would change and gives
// a token, and changes them when it is called again with that. It changes the user's own mods and
// the agent folder alone, and no file with text the user has not saved.
//
// The server listens on this computer alone and answers whoever has the token. Where it cannot
// listen, as where another program has the port, it stays off until PMT starts again. The reason is
// written to the app's own log and is the OffReason of DescribeServer.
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
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/agent"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/workspace"
)

// The environment variables that hold the server's address and its token, in PMT and so in every
// shell and agent it starts.
const (
	URLVariable   = "PMT_MCP_URL"
	TokenVariable = "PMT_MCP_TOKEN"
)

// serverPath is where the server answers at its address.
const serverPath = "/mcp"

// A Service runs the server and holds the edits it has offered.
type Service struct {
	app        *application.App
	config     *app.ConfigFile
	folders    app.Folders
	appService *app.Service
	workspace  *workspace.Service
	visual     *visual.Service

	// version is PMT's own, which an agent is told.
	version string

	server  *http.Server // nil while the server is off
	working sync.WaitGroup

	mu        sync.Mutex
	url       string        // guarded by mu
	token     string        // guarded by mu
	offReason string        // guarded by mu
	offered   []offeredEdit // the oldest first, guarded by mu
	pages     []Page        // guarded by mu
	view      View          // the one sent last, guarded by mu
}

// NewService returns a Service whose server is off.
func NewService(
	wailsApp *application.App, config *app.ConfigFile, folders app.Folders, appService *app.Service,
	workspaceService *workspace.Service, visualService *visual.Service, version string,
) *Service {
	return &Service{
		app: wailsApp, config: config, folders: folders, appService: appService, workspace: workspaceService,
		visual: visualService, version: version,
	}
}

// ServiceStartup starts the server, which listens until ServiceShutdown. A server that cannot start
// is no error here, since that would keep PMT from starting.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	if err := s.startServer(); err != nil {
		s.app.Logger.Error("PMT's tools for coding agents are off", "error", err)

		s.mu.Lock()
		s.offReason = err.Error()
		s.mu.Unlock()
	}

	return nil
}

// ServiceShutdown ends the server.
func (s *Service) ServiceShutdown() error {
	if s.server == nil {
		return nil
	}
	err := s.server.Close()
	s.working.Wait()

	return err
}

// A ToolServer is the server as an agent, or the user who registers one, is told of it.
type ToolServer struct {
	URL   string `json:"url"`
	Token string `json:"token"`

	// OffReason is why it is off, and "" while it listens.
	OffReason string `json:"offReason"`

	// Registrations are the texts that register it with each agent the user runs outside PMT.
	Registrations []agent.Registration `json:"registrations"`
}

// DescribeServer returns the server's address and token, with whether it listens.
func (s *Service) DescribeServer() ToolServer {
	s.mu.Lock()
	defer s.mu.Unlock()

	return ToolServer{
		URL: s.url, Token: s.token, OffReason: s.offReason, Registrations: agent.ListRegistrations(s.url, s.token),
	}
}

// CreateToken makes another token and puts it in place of the one before, which no longer answers.
// Every session that is open, and every agent registered outside PMT, has to be given the new one.
func (s *Service) CreateToken() error {
	token := rand.Text()
	if err := files.WriteContent(s.resolveTokenFile(), []byte(token+"\n")); err != nil {
		return err
	}

	return s.setToken(token)
}

func (s *Service) startServer() error {
	port := app.ReadSetting[int](app.PortSetting, s.config.Config().Settings)
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	s.setAddress(address)

	content, err := os.ReadFile(s.resolveTokenFile())
	token := strings.TrimSpace(string(content))
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	case token == "":
		err = s.CreateToken()
	default:
		err = s.setToken(token)
	}
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	s.setAddress(listener.Addr().String())

	s.server = &http.Server{Handler: s.newHandler(), ReadHeaderTimeout: 10 * time.Second}
	s.working.Go(func() {
		if err := s.server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			s.app.Logger.Error("serve PMT's tools to coding agents", "error", err)
		}
	})

	return os.Setenv(URLVariable, s.DescribeServer().URL)
}

// newHandler returns what answers at the server's path. It refuses a request without the token and
// one a web page of another site sent. An agent's names no site, and passes.
func (s *Service) newHandler() http.Handler {
	server := s.newServer()
	protocol := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true})

	verified := http.HandlerFunc(func(answer http.ResponseWriter, request *http.Request) {
		s.mu.Lock()
		want := "Bearer " + s.token
		s.mu.Unlock()

		if subtle.ConstantTimeCompare([]byte(request.Header.Get("Authorization")), []byte(want)) != 1 {
			http.Error(answer, "PMT's token is missing or wrong", http.StatusUnauthorized)

			return
		}

		protocol.ServeHTTP(answer, request)
	})

	paths := http.NewServeMux()
	paths.Handle(serverPath, http.NewCrossOriginProtection().Handler(verified))

	return paths
}

// newServer returns the protocol's server with the tools and the prompts.
func (s *Service) newServer() *sdk.Server {
	server := sdk.NewServer(
		&sdk.Implementation{Name: "pmt", Title: "Paradox Modding Tools", Version: s.version},
		&sdk.ServerOptions{Instructions: instructions},
	)
	for _, tool := range tools {
		tool.add(s, server, &sdk.Tool{
			Name: tool.Name, Title: tool.Title, Description: tool.Description,
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: tool.IsReadOnly},
		})
	}
	addPrompts(server)

	return server
}

func (s *Service) setAddress(address string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.url = "http://" + address + serverPath
}

func (s *Service) setToken(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.token = token

	return os.Setenv(TokenVariable, token)
}

func (s *Service) resolveTokenFile() string { return filepath.Join(s.folders.Config, "mcp-token") }
