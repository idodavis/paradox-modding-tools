package mcp

import (
	"encoding/json"
	"os"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/visual"
)

func TestService_listDLC(t *testing.T) {
	service, home := makeService(t, nil)
	client := connect(t, service)

	const wantNone = "The game is installed with no DLC."
	if got, isError := callTool(t, client, home, "list_dlc", nil); got != wantNone || isError {
		t.Errorf("list_dlc with no DLC = %q, an error: %t, want %q", got, isError, wantNone)
	}

	writeFile(t, home, "ck3/game/dlc/dlc003/dlc003.dlc", "name = \"The Northern Lords\"\nsteam_id = \"1303182\"\n")
	if got, isError := callTool(t, client, home, "list_dlc", nil); got != "The Northern Lords" || isError {
		t.Errorf("list_dlc = %q, an error: %t, want %q", got, isError, "The Northern Lords")
	}
}

func TestService_resolveCoat(t *testing.T) {
	const coatsPath = "common/coat_of_arms/coat_of_arms/feasts_coats.txt"
	service, home := makeService(t, map[string]string{coatsPath: "first = { }\nlast = { color1 = blue }\n"})

	answered, isError := callTool(t, connect(t, service), home, "resolve_coat",
		map[string]any{"path": "~/feasts/" + coatsPath, "line": 2})
	if isError {
		t.Fatalf("resolve_coat is an error: %s", answered)
	}

	var coat visual.Coat
	if err := json.Unmarshal([]byte(answered), &coat); err != nil {
		t.Fatalf("read the coat: %v", err)
	}
	if coat.Key != "last" || coat.Script != "color1 = blue" {
		t.Errorf("resolve_coat gives the coat %s with the script %q, want last with color1 = blue", coat.Key, coat.Script)
	}
}

func TestService_launchGame(t *testing.T) {
	service, home := makeService(t, nil)
	if err := os.Remove(files.Join(home, "ck3/binaries/ck3.exe")); err != nil {
		t.Fatalf("remove the game's program: %v", err)
	}

	if got, isError := callTool(t, connect(t, service), home, "launch_game", nil); !isError {
		t.Errorf("launch_game with no program = %q, want an error", got)
	}
}
