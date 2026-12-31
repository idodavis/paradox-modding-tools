package game

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
)

// pathKey is the key of a mod's folder in the launcher's file of the mod.
const pathKey = "path"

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

// listEnabledMods returns the path of each mod's launcher file, as mod/my_mod.mod, and makes the
// file of a mod that has none.
func (g *Game) listEnabledMods(userFolder string, folders []string) ([]string, error) {
	dir := filepath.Join(userFolder, LauncherModFolder)
	children, _ := os.ReadDir(dir) // a missing folder is made with the first file in it
	names := make(map[string]string)
	for _, child := range children {
		if path.Ext(child.Name()) == ".mod" {
			names[readLauncherPath(dir, child.Name())] = child.Name()
		}
	}

	enabled := make([]string, len(folders))
	for pos, folder := range folders {
		name, ok := names[files.FoldPath(folder)]
		if !ok {
			var err error
			if name, err = g.WriteLauncherDescriptor(dir, folder); err != nil {
				return nil, err
			}
		}

		enabled[pos] = path.Join(LauncherModFolder, name)
	}

	return enabled, nil
}

// WriteLauncherDescriptor writes the file by which the launcher knows the mod in folder to dir, the
// launcher's mod folder, and returns its name. It never writes over the file of another mod.
func (g *Game) WriteLauncherDescriptor(dir, folder string) (string, error) {
	descriptor, err := files.ReadText(resolveDescriptor(g, folder))
	if err != nil {
		return "", err
	}

	stem := filepath.Base(folder)
	if IsWorkshopFolder(g.ListWorkshopRoots(), folder) {
		stem = "ugc_" + stem // as the launcher names Steam's copies
	}

	name := stem + ".mod"
	for number := 2; files.IsFile(filepath.Join(dir, name)) &&
		readLauncherPath(dir, name) != files.FoldPath(folder); number++ {
		name = fmt.Sprintf("%s_%d.mod", stem, number)
	}

	source, tree := descriptor.Text, jomini.Parse(descriptor.Text)
	if old, ok := tree.FindChild(0, pathKey); ok {
		source, err = jomini.Apply(source, []jomini.Edit{{Span: tree.Statements[old].Span}})
		if err != nil {
			return "", err
		}
	}

	text := files.Text{
		Text: fmt.Sprintf("%s\n%s=\"%s\"\n",
			strings.TrimSpace(source), pathKey, filepath.ToSlash(folder)),
		Encoding: files.EncodingUTF8,
	}

	return name, files.WriteText(filepath.Join(dir, name), text)
}

// readLauncherPath returns the folded path of the mod that a launcher file in dir names, which may
// be relative to the user-data folder.
func readLauncherPath(dir, name string) string {
	text, _ := files.ReadText(filepath.Join(dir, name)) // one that cannot be read names no mod
	folder, _ := jomini.Parse(text.Text).FindChildValue(0, pathKey)
	if folder != "" && !filepath.IsAbs(folder) {
		folder = files.Join(filepath.Dir(dir), folder)
	}

	return files.FoldPath(folder)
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
		mods[pos] = map[string]any{"path": filepath.ToSlash(folder) + "/", "isEnabled": true}
	}

	own["isActive"], own["isAutomaticallySorted"], own["orderedListMods"] = true, false, mods
	if activeDLC != nil {
		own["DLC"] = activeDLC
	}

	return nil
}
