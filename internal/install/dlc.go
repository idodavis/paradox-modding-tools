package install

import (
	"encoding/json"
	"path/filepath"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// A DLC is one DLC of a game, as the file in its folder describes it.
type DLC struct {
	// Name is its name in English.
	Name string `json:"name"`

	// LocalizationKey is the key of its name in the game's languages.
	LocalizationKey string `json:"localizationKey"`

	SteamID string `json:"steamId"`
}

// ListDLC returns the DLC an install has the files of, in the order of their folders. What the
// store does not sell, as a folder several DLC share, is left out, and so is one that cannot be
// read.
func ListDLC(installFolder string) []DLC {
	var dlcs []DLC
	for _, extension := range []string{".dlc", ".dlc.json"} {
		// Glob fails only for a pattern that is not whole.
		paths, _ := filepath.Glob(filepath.Join(installFolder, GameFolder, DLCFolder, "*", "*"+extension))
		for _, path := range paths {
			if dlc := readDLC(path); dlc.SteamID != "" {
				dlcs = append(dlcs, dlc)
			}
		}

		// Victoria 3 describes each of its DLC in both.
		if len(dlcs) > 0 {
			break
		}
	}

	return dlcs
}

// readDLC returns what a DLC's file says of it, and the zero DLC for one that cannot be read.
func readDLC(path string) DLC {
	text, err := files.ReadText(path)
	if err != nil {
		return DLC{}
	}

	if !isJSON(path) {
		tree := jomini.Parse(text.Text)
		name, _ := tree.FindChildValue(0, "name")
		localizationKey, _ := tree.FindChildValue(0, "localizable_name")
		steamID, _ := tree.FindChildValue(0, "steam_id")

		return DLC{Name: name, LocalizationKey: localizationKey, SteamID: steamID}
	}

	var described struct {
		Name            string      `json:"name"`
		LocalizationKey string      `json:"localizable_name"`
		SteamID         json.Number `json:"steam_id"`
	}
	if err := json.Unmarshal([]byte(text.Text), &described); err != nil || described.SteamID == "0" {
		return DLC{}
	}

	return DLC{
		Name: described.Name, LocalizationKey: described.LocalizationKey, SteamID: described.SteamID.String(),
	}
}
