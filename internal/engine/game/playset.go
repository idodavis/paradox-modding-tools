package game

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
)

// Playset is one of the launcher's playsets.
type Playset struct {
	ID   string `json:"id"` // its place in a file that gives its playsets no id
	Name string `json:"name"`

	// Folders are those of the mods that are on, in load order, and OffFolders those of the rest.
	Folders    []string `json:"folders"`
	OffFolders []string `json:"offFolders"`
}

func (p *Playset) addMod(folder string, isOn bool) {
	switch {
	case folder == "": // a mod that the launcher has no folder of

	case isOn:
		p.Folders = append(p.Folders, filepath.Clean(folder))

	default:
		p.OffFolders = append(p.OffFolders, filepath.Clean(folder))
	}
}

// pathKey is the key of a mod's folder in the launcher's file of the mod and in a LoadOrderFile.
const pathKey = "path"

// launcherExt ends the name of the launcher's file of a mod.
const launcherExt = ".mod"

// ReadPlaysets returns the launcher's playsets from g's PlaysetsFile in userFolder, and none where
// the file is missing. It writes nothing, and waits up to a second for a launcher that does.
func (g *Game) ReadPlaysets(userFolder string) ([]Playset, error) {
	file := files.Join(userFolder, g.PlaysetsFile)
	if !files.IsFile(file) {
		return nil, nil
	}

	read := readPlaysetDatabase
	if path.Ext(file) == ".json" {
		read = readPlaysetJSON
	}

	playsets, err := read(file)
	if failure, ok := errors.AsType[*sqlite.Error](err); ok && failure.Code()&0xff == sqlite3.SQLITE_BUSY {
		return nil, errors.New("the launcher is saving its playsets; try again in a moment")
	}

	if err != nil {
		return nil, fmt.Errorf("the playsets in %s cannot be read: %w", file, err)
	}

	return playsets, nil
}

func readPlaysetDatabase(file string) ([]Playset, error) {
	source := url.URL{
		Scheme:   "file",
		Path:     "/" + strings.TrimPrefix(filepath.ToSlash(file), "/"),
		RawQuery: "mode=ro&_busy_timeout=1000",
	}
	database, err := sql.Open("sqlite", source.String())
	if err != nil {
		return nil, err
	}

	defer func() { _ = database.Close() }() // it has written nothing that could be lost

	rows, err := database.QueryContext(context.Background(), `
		SELECT p.id, p.name, COALESCE(m.dirPath, ''), COALESCE(pm.enabled, 0)
		FROM playsets p
		LEFT JOIN playsets_mods pm ON pm.playsetId = p.id
		LEFT JOIN mods m ON m.id = pm.modId
		WHERE NOT p.isRemoved
		ORDER BY COALESCE(p.isActive, 0) DESC, p.name, p.id, pm.position NULLS LAST`)
	if err != nil {
		return nil, err
	}

	defer func() { _ = rows.Close() }() // rows.Err has its error

	var playsets []Playset
	for rows.Next() {
		var playset Playset
		var folder string
		var isOn bool
		if err := rows.Scan(&playset.ID, &playset.Name, &folder, &isOn); err != nil {
			return nil, err
		}

		if len(playsets) == 0 || playsets[len(playsets)-1].ID != playset.ID {
			playsets = append(playsets, playset)
		}

		playsets[len(playsets)-1].addMod(folder, isOn)
	}

	return playsets, rows.Err()
}

func readPlaysetJSON(file string) ([]Playset, error) {
	const knownVersion = "1.0.0"

	text, err := files.ReadText(file)
	if err != nil {
		return nil, err
	}

	var content struct {
		Version  string `json:"file_version"`
		Playsets []struct {
			Name string `json:"name"`
			Mods []struct {
				Folder string `json:"path"`
				IsOn   bool   `json:"isEnabled"`
			} `json:"orderedListMods"`
		} `json:"playsets"`
	}
	if err := json.Unmarshal([]byte(text.Text), &content); err != nil {
		return nil, err
	}

	if content.Version != knownVersion {
		return nil, fmt.Errorf("unsupported file_version %q (PMT reads %s)", content.Version, knownVersion)
	}

	playsets := make([]Playset, len(content.Playsets))
	for pos, entry := range content.Playsets {
		playsets[pos] = Playset{ID: strconv.Itoa(pos), Name: entry.Name}
		for _, mod := range entry.Mods {
			playsets[pos].addMod(mod.Folder, mod.IsOn)
		}
	}

	return playsets, nil
}

// ListModFolders returns the folder of each mod in the launcher's mod folder under userFolder, and
// of each mod elsewhere that a launcher file there names.
func (g *Game) ListModFolders(userFolder string) []string {
	dir := filepath.Join(userFolder, LauncherModFolder)
	children, _ := os.ReadDir(dir) // a missing folder has no mods

	var folders []string
	for _, child := range children {
		folder := filepath.Join(dir, child.Name())
		if g.LauncherDescriptor && path.Ext(child.Name()) == launcherExt {
			folder = readLauncherPath(dir, child.Name())
		}

		if files.IsFile(resolveDescriptor(g, folder)) {
			folders = append(folders, folder)
		}
	}

	return folders
}

// WriteLoadOrder writes the mods in folders, in load order, to g's LoadOrderFile in userFolder, as
// the playset of the given name where the file holds playsets. All else in the file is kept, and
// one that cannot be read is an error and is left as it is.
func (g *Game) WriteLoadOrder(userFolder, playset string, folders []string) error {
	file := files.Join(userFolder, g.LoadOrderFile)
	text, err := files.ReadOptionalText(file)
	if err != nil {
		return err
	}

	fields, err := decodeFields(cmp.Or(text.Text, g.NewLoadOrder))
	if err != nil {
		return fmt.Errorf("%s cannot be read, so it was left as it is: %w", file, err)
	}

	if g.EnabledModsKey != "" {
		fields[g.EnabledModsKey], err = g.listEnabledMods(userFolder, folders)
	} else {
		err = activatePlayset(fields, playset, folders)
	}
	if err != nil {
		return fmt.Errorf("%s was left as it is: %w", file, err)
	}

	if text.Text, err = encodeFields(fields); err != nil {
		return err
	}

	text.Encoding = cmp.Or(text.Encoding, files.EncodingUTF8)

	return files.WriteText(file, text)
}

// listEnabledMods returns each mod as g's LoadOrderFile names it: by its folder, or by the path of
// its launcher file, as mod/my_mod.mod. It makes the launcher file of a mod that has none.
func (g *Game) listEnabledMods(userFolder string, folders []string) ([]any, error) {
	enabled := make([]any, len(folders))
	if !g.LauncherDescriptor {
		for pos, folder := range folders {
			enabled[pos] = map[string]any{pathKey: filepath.Clean(folder)}
		}

		return enabled, nil
	}

	dir := filepath.Join(userFolder, LauncherModFolder)
	children, _ := os.ReadDir(dir) // a missing folder is made with the first file in it
	names := make(map[string]string)
	for _, child := range children {
		if path.Ext(child.Name()) == launcherExt {
			names[files.FoldPath(readLauncherPath(dir, child.Name()))] = child.Name()
		}
	}

	for pos, folder := range folders {
		name, ok := names[files.FoldPath(folder)]
		if !ok {
			file := g.ResolveLauncherDescriptor(dir, folder)
			if err := g.WriteLauncherDescriptor(file, folder); err != nil {
				return nil, err
			}

			name = filepath.Base(file)
		}

		enabled[pos] = path.Join(LauncherModFolder, name)
	}

	return enabled, nil
}

// ResolveLauncherDescriptor returns the file in dir, the launcher's mod folder, by which the
// launcher knows the mod in folder. It is never the file of another mod.
func (g *Game) ResolveLauncherDescriptor(dir, folder string) string {
	stem := filepath.Base(folder)
	if IsWorkshopFolder(g.ListWorkshopRoots(), folder) {
		stem = "ugc_" + stem // as the launcher names Steam's copies
	}

	name := stem + launcherExt
	for number := 2; files.IsFile(filepath.Join(dir, name)) &&
		files.FoldPath(readLauncherPath(dir, name)) != files.FoldPath(folder); number++ {
		name = fmt.Sprintf("%s_%d%s", stem, number, launcherExt)
	}

	return filepath.Join(dir, name)
}

// WriteLauncherDescriptor writes file, which ResolveLauncherDescriptor names, from the descriptor
// of the mod in folder.
func (g *Game) WriteLauncherDescriptor(file, folder string) error {
	descriptor, err := files.ReadText(resolveDescriptor(g, folder))
	if err != nil {
		return err
	}

	source, tree := descriptor.Text, jomini.Parse(descriptor.Text)
	if old, ok := tree.FindChild(0, pathKey); ok {
		source, err = jomini.Apply(source, []jomini.Edit{{Span: tree.Statements[old].Span}})
		if err != nil {
			return err
		}
	}

	return files.WriteText(file, files.Text{
		Text: fmt.Sprintf("%s\n%s=\"%s\"\n",
			strings.TrimSpace(source), pathKey, filepath.ToSlash(folder)),
		Encoding: files.EncodingUTF8,
	})
}

// readLauncherPath returns the folder of the mod that a launcher file in dir names, which the file
// may write relative to the user-data folder.
func readLauncherPath(dir, name string) string {
	text, _ := files.ReadText(filepath.Join(dir, name)) // one that cannot be read names no mod
	folder, _ := jomini.Parse(text.Text).FindChildValue(0, pathKey)
	if folder != "" && !filepath.IsAbs(folder) {
		return files.Join(filepath.Dir(dir), folder)
	}

	return filepath.Clean(folder)
}

// activatePlayset gives the playset of the given name the mods in folders, adds it where there is
// none, and makes it the only active one. It takes over the DLC of the one that was active.
func activatePlayset(fields map[string]any, name string, folders []string) error {
	const nameKey = "name"

	playsets, ok := fields["playsets"].([]any)
	if !ok {
		return errors.New("it has no list of playsets")
	}

	var own map[string]any
	var activeDLC any
	for _, entry := range playsets {
		playset, ok := entry.(map[string]any)
		if !ok {
			return errors.New("one of its playsets cannot be read")
		}

		if playset["isActive"] == true {
			activeDLC = playset["DLC"]
		}

		if playset[nameKey] == name {
			own = playset
		}

		delete(playset, "isActive") // as the game writes one that is not active
	}

	if own == nil {
		own = map[string]any{nameKey: name}
		fields["playsets"] = append(playsets, own)
	}

	mods := make([]any, len(folders))
	for pos, folder := range folders {
		mods[pos] = map[string]any{pathKey: filepath.ToSlash(folder) + "/", "isEnabled": true}
	}

	own["isActive"], own["isAutomaticallySorted"], own["orderedListMods"] = true, false, mods
	if activeDLC != nil {
		own["DLC"] = activeDLC
	}

	return nil
}
