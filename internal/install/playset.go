package install

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // registers the driver a launcher's database is opened with

	"paradox-modding-tools/internal/files"
)

// A Playset is one of a launcher's playsets: a named list of mods in load order, each on or off.
type Playset struct {
	Name string `json:"name"`

	// Folders are the folders of the mods it has switched on, in its order, and OffFolders of
	// those it has switched off.
	Folders    []string `json:"folders"`
	OffFolders []string `json:"offFolders"`
}

// ListPlaysets returns the playsets the launcher keeps for an install's game: the active one
// first, where the launcher says which is, and the rest as it lists them. A mod whose folder it
// does not name is left out. It returns none where the game's facts name no file of playsets, and
// where that file is missing or cannot be read.
func ListPlaysets(game *Game, installFolder string) []Playset {
	userDataFolder := ResolveUserDataFolder(game, installFolder)
	if game.Playsets == "" || userDataFolder == "" {
		return nil
	}

	path := files.Join(userDataFolder, game.Playsets)
	if isJSON(path) {
		return readPlaysetsFile(path)
	}

	return readPlaysetsDatabase(path)
}

// add puts the folder of a mod among those the playset has switched on, or off.
func (p *Playset) add(folder string, isOn bool) {
	folder = filepath.Clean(filepath.FromSlash(folder))
	if isOn {
		p.Folders = append(p.Folders, folder)

		return
	}

	p.OffFolders = append(p.OffFolders, folder)
}

// readPlaysetsFile returns the playsets of a playsets.json, which the game itself writes.
func readPlaysetsFile(path string) []Playset {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var written struct {
		Playsets []struct {
			Name string `json:"name"`
			Mods []struct {
				Folder string `json:"path"`
				IsOn   bool   `json:"isEnabled"`
			} `json:"orderedListMods"`
		} `json:"playsets"`
	}

	// A field of another type than PMT reads is left empty, and the rest are read.
	_ = json.Unmarshal(content, &written)

	var playsets []Playset
	for _, current := range written.Playsets {
		playset := Playset{Name: current.Name}
		for _, mod := range current.Mods {
			playset.add(mod.Folder, mod.IsOn)
		}

		playsets = append(playsets, playset)
	}

	return playsets
}

// readPlaysetsDatabase returns the playsets of a launcher's SQLite database, which it opens read
// only. One the user removed in the launcher is left out.
func readPlaysetsDatabase(path string) []Playset {
	name := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: "mode=ro"}
	database, err := sql.Open("sqlite", name.String())
	if err != nil {
		return nil
	}
	defer func() { _ = database.Close() }()

	rows, err := database.Query(`
		select playsets.id, playsets.name, mods.dirPath, coalesce(playsets_mods.enabled, 1)
		from playsets
		left join playsets_mods on playsets_mods.playsetId = playsets.id
		left join mods on mods.id = playsets_mods.modId
		where playsets.isRemoved = 0
		order by playsets.isActive desc, playsets.name, playsets.id, playsets_mods.position`)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()

	var playsets []Playset
	lastID := ""
	for rows.Next() {
		var id, name string
		var folder sql.NullString
		var isOn bool

		// A row of another shape than PMT reads is passed over.
		if rows.Scan(&id, &name, &folder, &isOn) != nil {
			continue
		}

		if id != lastID {
			playsets, lastID = append(playsets, Playset{Name: name}), id
		}

		// A playset with no mod has one row, with no folder.
		if folder.Valid {
			playsets[len(playsets)-1].add(folder.String, isOn)
		}
	}

	if rows.Err() != nil {
		return nil
	}

	return playsets
}
