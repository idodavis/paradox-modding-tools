// Paradox Modding Tools is a desktop app for modding Crusader Kings III, Victoria 3 and Europa
// Universalis V.
//
// Run without flags, it opens the desktop app:
//
//	paradox-modding-tools
//
// When Publish talks to Steam, it invokes a second copy of the binary with --steam-publish,
// --steam-details, --steam-required, --steam-status or --steam-download and passes its JSON request
// on standard input.
package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	logservice "github.com/wailsapp/wails/v3/pkg/services/log"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/agent"
	"paradox-modding-tools/services/almanac"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/git"
	"paradox-modding-tools/services/health"
	"paradox-modding-tools/services/mcp"
	"paradox-modding-tools/services/patchcenter"
	"paradox-modding-tools/services/publish"
	"paradox-modding-tools/services/search"
	"paradox-modding-tools/services/terminal"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

//go:embed all:frontend/dist
var assets embed.FS

// version is set by the release build; a source run keeps app.DevBuild.
var version = app.DevBuild

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if served, err := publish.ServePublish(os.Args[1:]); served {
		return err
	}

	config, err := app.OpenConfig()
	if err != nil {
		return fmt.Errorf("open PMT's configuration folder (check user-folder permissions): %w", err)
	}

	logger, err := app.OpenLog(config, version)
	if err != nil {
		return fmt.Errorf("open pmt.log in %s (check folder permissions): %w", config.Folders.Log, err)
	}

	fetchClient := fetch.New(filepath.Join(config.Folders.Cache, "fetch"))
	jobs := &app.Jobs{}
	appService := &app.Service{Config: config, Client: fetchClient, Jobs: jobs, Build: version}
	workspaceService := &workspace.Service{Config: config, Jobs: jobs, Build: version}
	gitService := &git.Service{Workspace: workspaceService, Jobs: jobs}
	editorService := &editor.Service{Workspace: workspaceService}
	visualService := &visual.Service{Workspace: workspaceService}
	healthService := &health.Service{Workspace: workspaceService, Editor: editorService}
	almanacService := &almanac.Service{Workspace: workspaceService}
	wikiService := &wiki.Service{Workspace: workspaceService, Fetch: fetchClient, Jobs: jobs}
	patchCenterService := &patchcenter.Service{
		Workspace: workspaceService, Wiki: wikiService, Fetch: fetchClient, Jobs: jobs,
	}
	searchService := &search.Service{Workspace: workspaceService}
	publishService := &publish.Service{
		Workspace: workspaceService, Git: gitService, Fetch: fetchClient, Jobs: jobs,
	}
	mcpService := &mcp.Service{
		Workspace: workspaceService, Editor: editorService, Health: healthService,
		Almanac: almanacService, Wiki: wikiService, PatchCenter: patchCenterService,
		Visual: visualService, Search: searchService, Publish: publishService, Build: version,
	}
	terminalService := &terminal.Service{
		Workspace: workspaceService, Config: config, ExtraVariables: mcpService.ShellVariables,
	}
	agentService := &agent.Service{
		Workspace: workspaceService, MCP: mcpService, Fetch: fetchClient,
	}
	workspaceService.ListRunningAgents = agentService.ListRunningIn

	pmt := application.New(application.Options{
		Name:        "paradox-modding-tools",
		Description: "Desktop tools for Paradox Interactive game modding",
		Logger:      logger,
		Services: []application.Service{
			application.NewService(appService),
			application.NewService(logservice.New()),
			application.NewServiceWithOptions(workspaceService, application.ServiceOptions{Route: "/files"}),
			application.NewService(editorService),
			application.NewService(terminalService),
			application.NewService(visualService),
			application.NewService(healthService),
			application.NewService(almanacService),
			application.NewService(searchService),
			application.NewService(wikiService),
			application.NewService(patchCenterService),
			application.NewService(mcpService),
			application.NewService(agentService),
			application.NewService(gitService),
			application.NewService(publishService),
		},
		Assets: application.AssetOptions{
			Handler:        application.BundledAssetFileServer(assets),
			DisableLogging: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "com.idodavis.paradox-modding-tools",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { appService.FocusCurrentWindow() },
		},
	})

	if err := pmt.Run(); err != nil {
		return fmt.Errorf(
			"start the desktop window (check WebView2 on Windows or WebKitGTK 6 on Linux): %w", err,
		)
	}

	return nil
}
