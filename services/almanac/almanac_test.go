package almanac

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

var gateSubjects = map[string][]string{
	"ck3":  {"trade_good_types:trade_good_cattle", "buildings:castle_01", "events:birth.0001"},
	"vic3": {"goods:coal", "buildings:building_tooling_workshop", "technologies:mechanical_tools"},
	"eu5":  {"goods:lumber", "building_types:cathedral", "advances:artillery_institution_advance"},
}

var createApp = sync.OnceFunc(func() { application.New(application.Options{}) })

func TestService_BuildCanvasFixture(t *testing.T) {
	install, err := filepath.Abs(filepath.Join("..", "..", "internal", "testdata", "ck3"))
	if err != nil {
		t.Fatalf("resolve ck3 fixture: %v", err)
	}

	service := openService(t, "ck3", install)
	tabs := service.ListBrowserTabs()
	if len(tabs) == 0 {
		t.Fatal("ListBrowserTabs() returned no tabs on ck3 fixture")
	}

	sections := service.ListBrowser(tabs[0].Kinds, "", "", nil)
	if len(sections) == 0 {
		t.Fatalf("ListBrowser(%v) returned no sections", tabs[0].Kinds)
	}

	subjects := service.FindSubjects("v", 10)
	if len(subjects) == 0 {
		t.Fatal("FindSubjects(\"v\", 10) returned no subjects")
	}

	canvas, err := service.BuildCanvas(subjects[0].ID, service.Defaults())
	if err != nil || len(canvas.Nodes) == 0 {
		t.Errorf("BuildCanvas(%s) drew %d nodes, err = %v", subjects[0].ID, len(canvas.Nodes), err)
	}
}

func TestService_BuildInstalls(t *testing.T) {
	for gameID, subjects := range gateSubjects {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			service := openService(t, gameID, install)
			for _, subject := range subjects {
				canvas, err := service.BuildCanvas(subject, service.Defaults())
				if err != nil || len(canvas.Nodes) == 0 {
					t.Errorf(
						"BuildCanvas(%s) drew %d nodes, err = %v",
						subject,
						len(canvas.Nodes),
						err,
					)
				}

				if _, err := service.BuildDetail(subject); err != nil {
					t.Errorf("BuildDetail(%s): %v", subject, err)
				}
			}
		})
	}
}

func openService(t *testing.T, gameID, installPath string, mods ...app.Mod) *Service {
	t.Helper()

	createApp()
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatalf("open config: %v", err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: gameID, Path: installPath}}
		records.Workspaces = []app.Workspace{{
			ID:       "w1",
			Name:     "Test",
			Install:  "i1",
			Mods:     mods,
			Language: "english",
		}}

		return nil
	})
	if err != nil {
		t.Fatalf("seed config: %v", err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "test"}
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	wsp.Open("w1")
	if _, err := wsp.OpenWorkspace(); err != nil {
		t.Fatalf("open workspace: %v", err)
	}

	return &Service{Workspace: wsp}
}
