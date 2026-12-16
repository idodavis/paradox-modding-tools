package workspace

import (
	"path/filepath"
	"testing"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
)

func TestService_ListInstalls(t *testing.T) {
	service := makeService(t, map[string]string{"localization/english/a_l_english.yml": "l_english:\n"})

	installs := service.ListInstalls()
	if len(installs) != 1 || installs[0].ID != installID || installs[0].IsMissing {
		t.Fatalf("ListInstalls() = %+v, want the 1 install, which is not missing", installs)
	}
	if languages := installs[0].Languages; len(languages) != 1 || languages[0].Label != "English" {
		t.Errorf("ListInstalls() gives the languages %+v, want English", languages)
	}
}

func TestService_SaveInstall(t *testing.T) {
	service := makeService(t, nil, nil)
	before := service.config.Config().Installs[0]
	moved := filepath.Join(filepath.Dir(before.Folder), "moved")
	if err := files.Copy(before.Folder, moved); err != nil {
		t.Fatalf("copy the game: %v", err)
	}

	tests := []struct {
		name         string
		saved        app.Install
		wantName     string
		wantInstalls int
		wantErr      bool
	}{
		{
			name: "folder_without_the_game", saved: app.Install{Game: install.CK3, Folder: t.TempDir()},
			wantErr: true, wantInstalls: 1,
		},
		{name: "no_game", saved: app.Install{Folder: before.Folder}, wantErr: true, wantInstalls: 1},
		{
			name: "new", saved: app.Install{Game: install.CK3, Folder: moved},
			wantName: "Crusader Kings III", wantInstalls: 2,
		},
		{
			name: "moved", saved: app.Install{ID: installID, Game: install.CK3, Name: "Main", Folder: moved},
			wantName: "Main", wantInstalls: 2,
		},
	}

	openWorkspace(t, service)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			id, err := service.SaveInstall(test.saved)
			if gotErr := err != nil; gotErr != test.wantErr {
				t.Fatalf("SaveInstall() error = %v, want error presence = %t", err, test.wantErr)
			}

			config := service.config.Config()
			if count := len(config.Installs); count != test.wantInstalls {
				t.Errorf("SaveInstall() left %d installs, want %d", count, test.wantInstalls)
			}
			if test.wantErr {
				return
			}

			got, err := config.LookupInstall(id)
			if err != nil || got.Name != test.wantName || got.Version.String() != "1.0.0" {
				t.Errorf("SaveInstall() kept %+v, %v, want the name %q and version 1.0.0", got, err, test.wantName)
			}
		})
	}

	if got := service.FindOpenWorkspace().LoadOrder.Mounts.Roots[0].Folder; !files.IsUnder(moved, got) {
		t.Errorf("after its install moved the open workspace reads %s, want a folder below %s", got, moved)
	}
}

func TestService_DeleteInstall(t *testing.T) {
	service := makeService(t, nil)
	openWorkspace(t, service)
	if err := service.DeleteInstall(installID); err == nil {
		t.Error("DeleteInstall() of an install a workspace uses returned no error, want one")
	}

	if err := service.DeleteWorkspace(workspaceID, DeleteOptions{}); err != nil {
		t.Fatalf("DeleteWorkspace() returned an error: %v", err)
	}
	if err := service.DeleteInstall(installID); err != nil {
		t.Fatalf("DeleteInstall() returned an error: %v", err)
	}
	if count := len(service.config.Config().Installs); count != 0 || files.IsFolder(service.resolveCacheFolder(installID)) {
		t.Errorf("DeleteInstall() left %d installs or the cache, want neither", count)
	}
}

func TestService_RescanInstall(t *testing.T) {
	service := makeService(t, nil)
	scannedAt := openWorkspace(t, service).Install.ScannedAt

	// The clock of Windows moves on in steps, and a scan of so small a game is shorter than one.
	time.Sleep(20 * time.Millisecond)
	if err := service.RescanInstall(installID); err != nil {
		t.Fatalf("RescanInstall() returned an error: %v", err)
	}
	if got := service.FindOpenWorkspace().Install.ScannedAt; !got.After(scannedAt) {
		t.Errorf("after RescanInstall() the open workspace was scanned at %v, want after %v", got, scannedAt)
	}

	service.CloseWorkspace()
	if err := service.RescanInstall(installID); err != nil {
		t.Fatalf("RescanInstall() returned an error: %v", err)
	}
	if kept := service.config.Config().Installs[0]; !kept.ScannedAt.IsZero() {
		t.Errorf("after RescanInstall() with nothing open the install was scanned at %v, want never", kept.ScannedAt)
	}
}
