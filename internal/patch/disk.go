package patch

import (
	"embed"
	"errors"
	"path"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

// A game's patches and its newest snapshot are two files in a folder named for the game's ID. PMT
// ships one such folder for each game, and Write keeps the user's own in another place.
const (
	patchesFile  = "patches.gob"
	snapshotFile = "snapshot.gob"
)

// Read returns a game's patches: those PMT ships, and those Write made in the given folder for the
// versions PMT does not ship. A shipped patch stands over the user's own of the same version,
// unless only the user's has the version's dumps. It returns an error only where what PMT ships
// cannot be read, and otherwise at least one patch.
func Read(folder string, id install.ID) (Patches, error) {
	var patches, own Patches
	if err := readShipped(id, patchesFile, &patches); err != nil {
		return nil, err
	}

	if files.ReadGob(makePath(folder, id, patchesFile), &own) != nil {
		return patches, nil
	}

	for _, patch := range own {
		isSame := func(shippedPatch Patch) bool { return shippedPatch.Version.Compare(patch.Version) == 0 }
		position := slices.IndexFunc(patches, isSame)
		if position < 0 || patch.HasDumps && !patches[position].HasDumps {
			patches = patches.replace(patch)
		}
	}

	return patches, nil
}

// ReadSnapshot returns the newest snapshot of a game: the user's own, or the one PMT ships. Its
// dumps stand in for those of an install that has none. It returns an error only where the shipped
// one cannot be read.
func ReadSnapshot(folder string, id install.ID) (*Snapshot, error) {
	kept, own := &Snapshot{}, &Snapshot{}
	if err := readShipped(id, snapshotFile, kept); err != nil {
		return nil, err
	}

	if files.ReadGob(makePath(folder, id, snapshotFile), own) != nil {
		return kept, nil
	}

	order := own.Version.Compare(kept.Version)
	if order > 0 || order == 0 && own.HasDumps && !kept.HasDumps {
		return own, nil
	}

	return kept, nil
}

// NeedsSnapshot reports whether Write has anything to keep of an install's version: one newer than
// every patch, or the newest one's own dumps where they came after its patch. A version that is no
// number, as the build that Europa Universalis V reads as until it has run once after an update,
// needs none.
func (p Patches) NeedsSnapshot(version install.Version, hasDumps bool) bool {
	last := p[len(p)-1]
	order := version.Compare(last.Version)

	return version.FirstTwoNumbers() != "" && (order > 0 || order == 0 && hasDumps && !last.HasDumps)
}

// Write keeps the snapshot of an install's version, where NeedsSnapshot asks for one, in place of
// the last one in the folder, and the patch between the two. It returns the game's patches with
// that one, which are whole even where the files cannot be written. Dumps that came after their
// version's patch are joined to it.
func Write(folder string, gameSchema *schema.Schema, patches Patches, snapshot *Snapshot) (Patches, error) {
	kept, err := ReadSnapshot(folder, gameSchema.Game)
	if err != nil {
		return patches, err
	}

	patch := patches[len(patches)-1]
	if patch.Version.Compare(snapshot.Version) == 0 {
		patch.HasDumps = true
		patch.KeyDifferences = joinDumps(patch.KeyDifferences, compareDumps(gameSchema, kept, snapshot))
	} else {
		patch = Compare(gameSchema, kept, snapshot)
	}

	next := *snapshot
	if !next.HasDumps {
		next.Dumps = kept.Dumps
	}

	var own Patches
	if files.ReadGob(makePath(folder, gameSchema.Game, patchesFile), &own) != nil {
		own = nil
	}

	return patches.replace(patch), errors.Join(
		files.WriteGob(makePath(folder, gameSchema.Game, patchesFile), own.replace(patch)),
		files.WriteGob(makePath(folder, gameSchema.Game, snapshotFile), next),
	)
}

// replace returns the patches with one put where that of its version was, or among them where there
// was none.
func (p Patches) replace(patch Patch) Patches {
	replaced := slices.DeleteFunc(slices.Clone(p), func(other Patch) bool {
		return other.Version.Compare(patch.Version) == 0
	})
	replaced = append(replaced, patch)
	slices.SortFunc(replaced, func(older, other Patch) int { return older.Version.Compare(other.Version) })

	return replaced
}

// makePath returns the path of one of a game's two files.
func makePath(folder string, id install.ID, name string) string {
	return files.Join(folder, path.Join(string(id), name))
}

// shipped holds the two files of each game, as the generate command wrote them.
//
//go:embed shipped
var shipped embed.FS

// readShipped fills a value from one of the files PMT ships of a game.
func readShipped(id install.ID, name string, value any) error {
	content, err := shipped.Open(path.Join("shipped", string(id), name))
	if err != nil {
		return err
	}
	// A file of the program itself loses nothing where it fails to close.
	defer func() { _ = content.Close() }()

	return files.DecodeGob(content, value)
}
