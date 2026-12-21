package mcp

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/visual"
	"paradox-modding-tools/services/workspace"
)

func TestService_ServiceStartup(t *testing.T) {
	service, _ := makeService(t, nil)
	startServer(t, service, 0)

	server := service.DescribeServer()
	if server.OffReason != "" || server.Token == "" || len(server.Registrations) == 0 {
		t.Fatalf("DescribeServer() = %+v, want a server that listens, with a token", server)
	}
	if url, token := os.Getenv(URLVariable), os.Getenv(TokenVariable); url != server.URL || token != server.Token {
		t.Errorf("the environment has %q and %q, want %q and %q", url, token, server.URL, server.Token)
	}

	if err := service.CreateToken(); err != nil {
		t.Fatalf("CreateToken() returned an error: %v", err)
	}

	newToken := service.DescribeServer().Token
	tests := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{name: "no_token", want: http.StatusUnauthorized},
		{
			name:    "token_before",
			headers: map[string]string{"Authorization": "Bearer " + server.Token},
			want:    http.StatusUnauthorized,
		},
		{name: "token", headers: map[string]string{"Authorization": "Bearer " + newToken}, want: http.StatusOK},
		{
			name:    "web_page",
			headers: map[string]string{"Authorization": "Bearer " + newToken, "Sec-Fetch-Site": "cross-site"},
			want:    http.StatusForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := strings.NewReader(`{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}`)
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, body)
			if err != nil {
				t.Fatalf("make the request: %v", err)
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			for key, value := range test.headers {
				request.Header.Set(key, value)
			}

			answer, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatalf("send the request: %v", err)
			}
			if err := answer.Body.Close(); err != nil {
				t.Errorf("close the answer: %v", err)
			}
			if answer.StatusCode != test.want {
				t.Errorf("the server answers %d, want %d", answer.StatusCode, test.want)
			}
		})
	}
}

func TestService_ServiceStartupTokenKept(t *testing.T) {
	service, _ := makeService(t, nil)
	writeFile(t, service.folders.Config, "mcp-token", "kept\n")
	startServer(t, service, 0)

	if got := service.DescribeServer().Token; got != "kept" {
		t.Errorf("DescribeServer().Token = %q, want %q", got, "kept")
	}
}

func TestService_ServiceStartupPortTaken(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("take a port: %v", err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Errorf("free the port: %v", err)
		}
	})

	service, _ := makeService(t, nil)
	startServer(t, service, listener.Addr().(*net.TCPAddr).Port)

	if service.DescribeServer().OffReason == "" {
		t.Error("DescribeServer() has no OffReason, and another program has the port")
	}
}

// startServer starts a service's server at a port until the test ends.
func startServer(t *testing.T, service *Service, port int) {
	t.Helper()

	// The service sets these for the whole process, and Setenv puts them back.
	t.Setenv(URLVariable, "")
	t.Setenv(TokenVariable, "")

	err := service.config.Edit(app.SectionSettings, func(config *app.Config) error {
		config.Settings = map[app.SettingKey]any{app.PortSetting: port}

		return nil
	})
	if err != nil {
		t.Fatalf("write the config: %v", err)
	}

	if err := service.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatalf("ServiceStartup() returned an error: %v", err)
	}
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
	})
}

const (
	modID      = "feasts"
	externalID = "other"

	traitsPath = "common/traits/00_traits.txt"
	textsPath  = "localization/english/feasts_l_english.yml"
)

// makeService returns a service with a small Crusader Kings III open, a mod of the given files and
// after it an external one, and the folder all three are in: the game in ck3, and the mods in
// feasts and other.
func makeService(t *testing.T, mod map[string]string) (service *Service, home string) {
	t.Helper()

	home = t.TempDir()
	for _, variable := range []string{"HOME", "USERPROFILE", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(variable, home)
	}
	for _, variable := range []string{"TMP", "TMPDIR"} {
		t.Setenv(variable, filepath.Join(home, "tmp"))
	}

	for relativePath, text := range map[string]string{
		"ck3/launcher/launcher-settings.json": fmt.Sprintf(`{"rawVersion": "1.0.0", "gameDataPath": %q}`,
			filepath.ToSlash(filepath.Join(home, "user data"))),
		"ck3/binaries/ck3.exe":                "",
		"ck3/game/common/traits/_traits.info": "",
		"ck3/game/" + traitsPath:              "lustful = { }\ncalm = { opposites = { lustful } }\n",
		"ck3/game/localization/english/traits_l_english.yml": "\xef\xbb\xbfl_english:\n trait_lustful: \"Lustful\"\n" +
			" trait_lustful_desc: \"Wants.\"\n trait_calm: \"Calm\"\n trait_calm_desc: \"Rests.\"\n",
		// Dumps newer than the game's program are current, and far smaller than the ones PMT ships.
		"user data/logs/effects.log":        "Effect Documentation:\n\n--------------------\n\nadd_gold - Adds gold\nSupported Scopes: character\n",
		"feasts/descriptor.mod":             "name=\"Feasts\"\nsupported_version=\"1.0.*\"\n",
		"other/descriptor.mod":              "name=\"Other\"\nsupported_version=\"1.0.*\"\n",
		"other/common/traits/01_traits.txt": "shy = { }\n",
	} {
		writeFile(t, home, relativePath, text)
	}
	for relativePath, text := range mod {
		writeFile(t, filepath.Join(home, modID), relativePath, text)
	}

	folders := app.Folders{
		Config: filepath.Join(home, "pmt"), Cache: filepath.Join(home, "pmt", "cache"),
		Patches: filepath.Join(home, "pmt", "patches"), Trash: filepath.Join(home, "pmt", "trash"),
	}
	testApp := application.New(application.Options{})
	config := app.OpenConfig(testApp, filepath.Join(folders.Config, "config.json"))
	err := config.Edit("", func(config *app.Config) error {
		config.Installs = []app.Install{{ID: "install", Game: install.CK3, Name: "CK3", Folder: filepath.Join(home, "ck3")}}
		config.Workspaces = []app.Workspace{{
			ID: "workspace", Name: "Feasts", InstallID: "install", AgentFolder: filepath.Join(home, "agents"),
			Mods: []app.Mod{
				{ID: modID, Folder: filepath.Join(home, modID)},
				{ID: externalID, Folder: filepath.Join(home, externalID), IsExternal: true},
			},
		}}

		return nil
	})
	if err != nil {
		t.Fatalf("write the config: %v", err)
	}

	jobs := app.NewRunningJobs(testApp)
	appService := app.NewService(testApp, config, jobs, folders, nil, app.DevVersion, "")
	workspaces := workspace.NewService(testApp, config, jobs, folders, appService, nil)
	t.Cleanup(func() {
		if err := workspaces.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
	})
	if err := workspaces.OpenWorkspace("workspace"); err != nil {
		t.Fatalf("OpenWorkspace() returned an error: %v", err)
	}

	return NewService(testApp, config, folders, appService, workspaces, visual.NewService(workspaces), "1.0.0"), home
}

// writeFile writes a file below a folder and returns its path.
func writeFile(t *testing.T, folder, relativePath, text string) string {
	t.Helper()

	path := files.Join(folder, relativePath)
	if err := files.WriteContent(path, []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}

	return path
}
