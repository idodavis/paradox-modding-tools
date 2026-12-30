package game

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" database/sql driver
)

// ErrUnsupportedPlaysetVersion is returned when a JSON playsets file carries an unknown
// file_version.
var ErrUnsupportedPlaysetVersion = errors.New("the playset file is of an unknown version")

// Playset is a named list of mod folders in load order from a game's launcher.
type Playset struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`

	// Folders and OffFolders hold the enabled and disabled mod folders in load order.
	Folders    []string `json:"folders"`
	OffFolders []string `json:"offFolders"`
}

// ReadPlaysetsFile reads launcher playsets from a SQLite database or JSON playsets file. A missing
// file returns nil with no error.
func ReadPlaysetsFile(filePath string) ([]Playset, error) {
	if filePath == "" {
		return nil, nil
	}

	if strings.EqualFold(filepath.Ext(filePath), ".json") {
		return readPlaysetsJSON(filePath)
	}

	return readPlaysetsSQLite(filePath)
}

func readPlaysetsSQLite(filePath string) ([]Playset, error) {
	_, err := os.Stat(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	abs, err := filepath.Abs(filePath)
	if err != nil {
		return nil, err
	}

	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}

	uri := url.URL{Scheme: "file", Path: slashed, RawQuery: "mode=ro&_busy_timeout=0"}
	conn, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}

	// Read-only connection; close errors carry no recovery action.
	defer func() { _ = conn.Close() }()

	rows, err := conn.QueryContext(context.Background(), `
		SELECT p.id, p.name, p.isActive, m.dirPath, pm.enabled
		FROM playsets p
		LEFT JOIN playsets_mods pm ON pm.playsetId = p.id
		LEFT JOIN mods m ON m.id = pm.modId
		WHERE COALESCE(p.isRemoved, 0) = 0
		ORDER BY COALESCE(p.isActive, 0) DESC, p.name ASC, p.id ASC,
			pm.position IS NULL, pm.position ASC, pm.rowid ASC`)
	if err != nil {
		return nil, fmt.Errorf("playsets %s: %w", filePath, err)
	}

	// Read-only cursor; close errors carry no recovery action.
	defer func() { _ = rows.Close() }()

	var list []Playset
	byID := make(map[string]int)
	for rows.Next() {
		var (
			id, title string
			active    sql.NullInt64
			folder    sql.NullString
			enabled   sql.NullInt64
		)
		if err := rows.Scan(&id, &title, &active, &folder, &enabled); err != nil {
			return nil, err
		}

		idx, ok := byID[id]
		if !ok {
			idx = len(list)
			byID[id] = idx
			list = append(list, Playset{Name: title, Active: active.Valid && active.Int64 == 1})
		}

		if !folder.Valid || folder.String == "" {
			continue
		}

		if enabled.Valid && enabled.Int64 == 1 {
			list[idx].Folders = append(list[idx].Folders, folder.String)

			continue
		}

		list[idx].OffFolders = append(list[idx].OffFolders, folder.String)
	}

	return list, rows.Err()
}

func readPlaysetsJSON(filePath string) ([]Playset, error) {
	const expectedJSONVersion = "1.0.0"

	raw, err := os.ReadFile(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var parsed struct {
		FileVersion string `json:"file_version"`
		Playsets    []struct {
			Name   string `json:"name"`
			Active bool   `json:"isActive"`
			Mods   []struct {
				Path    string `json:"path"`
				Enabled bool   `json:"isEnabled"`
			} `json:"orderedListMods"`
		} `json:"playsets"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	if parsed.FileVersion != expectedJSONVersion {
		return nil, fmt.Errorf("%w: file_version %q", ErrUnsupportedPlaysetVersion, parsed.FileVersion)
	}

	list := make([]Playset, 0, len(parsed.Playsets))
	for _, entry := range parsed.Playsets {
		playset := Playset{Name: entry.Name, Active: entry.Active}
		for _, mod := range entry.Mods {
			if mod.Path == "" {
				continue
			}

			if mod.Enabled {
				playset.Folders = append(playset.Folders, mod.Path)

				continue
			}

			playset.OffFolders = append(playset.OffFolders, mod.Path)
		}

		list = append(list, playset)
	}

	return list, nil
}
