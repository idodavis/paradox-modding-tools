// Paradox Modding Tools is a desktop app for writing mods of Crusader Kings III, Victoria 3 and
// Europa Universalis V.
//
// It is run with no argument. Publish starts a second copy of it that uploads a mod to the
// Workshop, which this build refuses:
//
//	paradox-modding-tools --steam-publish
package main

import (
	"embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/agent"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/git"
	"paradox-modding-tools/services/mcp"
	"paradox-modding-tools/services/search"
	"paradox-modding-tools/services/terminal"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

//go:embed all:frontend/dist
var assets embed.FS

// The build of a release sets its version, and the public key its files are signed with, in
// base64.
var (
	version   = app.DevVersion
	publicKey string
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run makes the app with its services and its main window, and returns when the app closes.
func run() error {
	const (
		name      = "Paradox Modding Tools"
		uniqueID  = "com.idodavis.paradox-modding-tools"
		steamFlag = "--steam-publish"
	)

	if slices.Contains(os.Args[1:], steamFlag) {
		return errors.New("this build of PMT uploads nothing to Steam: upload the mod with the game's launcher")
	}

	folders, err := app.ResolveFolders(version)
	if err != nil {
		return fmt.Errorf("PMT finds no user folder to keep its files in: %w", err)
	}
	logger, logFile, err := app.OpenLog(folders.Config)
	if err != nil {
		return fmt.Errorf("PMT cannot write its log in %s, so check that the folder can be written to: %w",
			folders.Config, err)
	}
	// The log closes as PMT ends, when a failure to close it has nowhere left to be written.
	defer func() { _ = logFile.Close() }()

	var appService *app.Service
	wailsApp := application.New(application.Options{
		Name:    name,
		Logger:  logger,
		Windows: application.WindowsOptions{WebviewUserDataPath: folders.WebView},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
			// A line for every file the frontend loads would fill the log.
			DisableLogging: true,
		},
		// Two copies would each write config.json over the other's.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: uniqueID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if err := appService.ShowAppWindow(app.MainWindowName); err != nil {
					logger.Error("show PMT when it is started again", "error", err)
				}
			},
		},
	})

	config := app.OpenConfig(wailsApp, filepath.Join(folders.Config, "config.json"))
	jobs := app.NewRunningJobs(wailsApp)
	client := fetch.New(filepath.Join(folders.Cache, "fetched"))

	appService = app.NewService(wailsApp, config, jobs, folders, client, version, publicKey)
	workspaceService := workspace.NewService(wailsApp, config, jobs, folders, appService, agent.ListHomePaths())
	editorService := editor.NewService(config, workspaceService)
	searchService := search.NewService(wailsApp, workspaceService)
	gitService := git.NewService(wailsApp, jobs, workspaceService)
	terminalService := terminal.NewService(wailsApp, config, workspaceService)
	visualService := visual.NewService(workspaceService)
	wikiService := wiki.NewService(wailsApp, client, jobs, workspaceService)
	agentService := agent.NewService(wailsApp, config, jobs, folders, client, workspaceService)
	mcpService := mcp.NewService(wailsApp, config, folders, appService, workspaceService, visualService, version)

	wailsApp.RegisterService(application.NewService(appService))
	wailsApp.RegisterService(application.NewServiceWithOptions(workspaceService, application.ServiceOptions{Route: "/files"}))
	wailsApp.RegisterService(application.NewService(editorService))
	wailsApp.RegisterService(application.NewService(searchService))
	wailsApp.RegisterService(application.NewService(gitService))
	wailsApp.RegisterService(application.NewService(terminalService))
	wailsApp.RegisterService(application.NewService(visualService))
	wailsApp.RegisterService(application.NewService(wikiService))
	wailsApp.RegisterService(application.NewService(agentService))
	wailsApp.RegisterService(application.NewService(mcpService))

	app.OpenMainWindow(wailsApp, config, name)

	return wailsApp.Run()
}
