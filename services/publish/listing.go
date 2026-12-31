package publish

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// Preview is one gallery image or video attached to a Workshop listing.
type Preview struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	URL   string `json:"url"`
	Video string `json:"video"`
	Bytes int64  `json:"bytes"`

	// Position is where Steam has it among all the previews of its item, of which PMT lists some.
	Position uint32 `json:"-"`
}

// Dependency is one mod that a listing's mod needs, or that a collection holds.
type Dependency struct {
	Mod        string `json:"mod"` // its id, or "" for one that is not in the workspace
	Name       string `json:"name"`
	WorkshopID string `json:"workshopId"`

	// MissingFolder is the folder of a collection's mod that is no longer on the disk, or "".
	MissingFolder string `json:"missingFolder,omitempty"`
}

// Listing holds one Workshop listing stored in a mod's files (key "" for the primary listing, or a
// game version for an older listing), or the one of a workspace's collection.
type Listing struct {
	// Collection is true for a collection, whose Dependencies are its mods in load order. It has no
	// files, versions or DLC.
	Collection bool `json:"collection"`

	Key              string       `json:"key"`
	WorkshopID       string       `json:"workshopId"`
	Title            string       `json:"title"`
	Version          string       `json:"version"`
	SupportedVersion string       `json:"supportedVersion"`
	Release          string       `json:"release"`
	Description      string       `json:"description"`
	Changelog        string       `json:"changelog"`
	Thumbnail        string       `json:"thumbnail"`
	Previews         []Preview    `json:"previews"`
	Tags             []string     `json:"tags"`
	VersionTag       string       `json:"versionTag"`
	DLC              []string     `json:"dlc"`
	Dependencies     []Dependency `json:"dependencies"`
	Archive          string       `json:"archive"`

	// Obstacles are why Steam would refuse the listing, in sentences.
	Obstacles []string `json:"obstacles,omitempty"`
}

// Upload lists the files included in and excluded from a listing's next upload.
type Upload struct {
	Files []game.File `json:"files"`
	Bytes int64       `json:"bytes"`

	// Excluded has the rule that leaves each file out, whose File names its IgnoreRules.
	Excluded map[string]files.IgnoreRule `json:"excluded"`

	// IgnoreRules are in the order they are read. The first that covers a file leaves it out.
	IgnoreRules []IgnoreRules `json:"ignoreRules"`
}

// IgnoreRules is the ignore rules of one file of the mod, or some of PMT's own.
type IgnoreRules struct {
	Name    string       `json:"name"`
	Reason  string       `json:"reason"`
	Missing bool         `json:"missing"` // whether the mod has no such file
	Rules   files.Ignore `json:"rules"`
}

type uploadArchive struct {
	files      fs.FS
	root       string
	descriptor string
	text       []byte
	archive    io.Closer
}

const (
	previewImage = "image"
	previewVideo = "video"

	changelogFile  = "changelog.bbcode"
	dlcFile        = "dlc.txt"
	previewsFolder = "previews"
	videosFile     = previewsFolder + "/videos.txt"
	listingFile    = "listing.json"

	gitignoreFile = ".gitignore"
	ignoreFile    = ".workshop-ignore"
)

var listingVersionRegexp = regexp.MustCompile(`^\d+\.\d+(\.\d+){0,2}(\.\*)?$`)

// ReadListing returns modID's primary listing ("") or older version listing. For [CollectionID] it
// is the listing of the workspace's collection, as in every call that takes a mod's id.
func (s *Service) ReadListing(modID, listingKey string) (Listing, error) {
	_, _, listing, err := s.findListing(modID, listingKey)

	return listing, err
}

func (s *Service) findListing(
	modID, listingKey string,
) (*workspace.Workspace, workspace.Mod, Listing, error) {
	ws, mod, err := s.findMod(modID)
	if err != nil {
		return nil, workspace.Mod{}, Listing{}, err
	}

	// The workspace has a changed descriptor only a moment after the disk. One that cannot be read
	// stays as the workspace has it.
	if descriptor, err := game.ReadDescriptor(ws.Game, mod.Folder); err == nil {
		mod.Descriptor = descriptor
	}

	dir, err := findListingFolder(mod, listingKey)
	if err != nil {
		return nil, workspace.Mod{}, Listing{}, err
	}

	listing, err := loadListingRecord(mod, dir, listingKey)
	if err != nil {
		return nil, workspace.Mod{}, Listing{}, err
	}

	versions := s.listVersionTags(ws.Game.SteamAppID)
	listing.Tags = toCategoryTags(versions, listing.Tags)
	listing.Release = game.ResolveRelease(listing.SupportedVersion)
	listing.VersionTag = resolveVersionTag(versions, listing.SupportedVersion)

	mods := s.Workspace.ListModsOf(ws)
	listing.Dependencies = make([]Dependency, len(mod.Descriptor.Dependencies))
	for position, dependency := range mod.Descriptor.Dependencies {
		required, _ := workspace.FindMod(mods, dependency)
		listing.Dependencies[position] = Dependency{
			Mod:        required.ID,
			Name:       cmp.Or(required.Descriptor.Name, dependency.ID),
			WorkshopID: required.ResolveWorkshopID(),
		}
	}

	if listing.Collection {
		listing.Dependencies = listCollectionMods(mods)
	}

	listing, err = loadListingFiles(dir, listing)
	listing.Obstacles = listObstacles(listing)

	return ws, mod, listing, err
}

func listObstacles(listing Listing) []string {
	var obstacles []string
	if listing.Title == "" {
		obstacles = append(obstacles, "Give the listing a title to upload it.")
	}

	description, subject := listing.Description, "The description is"
	if listing.Collection {
		description = addLoadOrder(description, listing.Dependencies)
		subject = "The description with the load order is"
		for _, mod := range listing.Dependencies {
			if mod.MissingFolder != "" {
				obstacles = append(obstacles, "The mod folder "+mod.MissingFolder+
					" was not found. Locate or remove the mod in Load Order.")
			}
		}

		if len(listWorkshopIDs(listing.Dependencies)) == 0 {
			obstacles = append(obstacles, "None of the workspace's mods is on the Workshop.")
		}
	}

	// Steam's limits are in bytes, here without the end mark of a text.
	limits := []struct {
		subject string
		text    string
		bytes   int
	}{
		{"The title is", listing.Title, 128},
		{subject, description, 7999},
		{"The change note is", listing.Changelog, 7999},
		{"The tags are", strings.Join(toSentTags(listing), ","), 1024},
	}
	for _, limit := range limits {
		if over := len(limit.text) - limit.bytes; over > 0 {
			obstacles = append(obstacles, describeExcess(limit.subject, over, limit.bytes)+
				" Accented and non-Latin letters take 2 or more.")
		}
	}

	pictures := []string{listing.Thumbnail}
	for _, preview := range listing.Previews {
		pictures = append(pictures, preview.Path)
	}

	// PMT makes any other picture smaller itself.
	for _, picture := range pictures {
		stat, err := os.Stat(picture)
		if err != nil || !strings.EqualFold(filepath.Ext(picture), ".gif") {
			continue
		}

		if over := int(stat.Size()) - (pictureBytes - 1); over > 0 {
			subject := "The GIF " + filepath.Base(picture) + " is"
			obstacles = append(obstacles, describeExcess(subject, over, pictureBytes-1))
		}
	}

	return obstacles
}

func describeExcess(subject string, over, limit int) string {
	unit := "bytes"
	if over == 1 {
		unit = "byte"
	}

	return message.NewPrinter(language.English).Sprintf(
		"%s %d %s over Steam's limit of %d.", subject, over, unit, limit,
	)
}

func resolveListingFolder(mod workspace.Mod, listingKey string) string {
	if mod.ID == CollectionID {
		return mod.Folder
	}

	return files.Join(mod.Folder, path.Join(workspace.WorkshopFolder, listingKey))
}

func findListingFolder(mod workspace.Mod, listingKey string) (string, error) {
	if listingKey != "" && !isListing(mod, listingKey) {
		return "", fmt.Errorf("the mod has no listing for game %s", listingKey)
	}

	return resolveListingFolder(mod, listingKey), nil
}

func isListing(mod workspace.Mod, listingKey string) bool {
	return files.IsFile(files.Join(resolveListingFolder(mod, listingKey), listingFile))
}

// hasRecord reports whether a listing has a listing.json of its own. A mod's listing is in the
// mod's descriptor.
func hasRecord(mod workspace.Mod, listingKey string) bool {
	return listingKey != "" || mod.ID == CollectionID
}

// readRecord reads the listing.json in dir. A collection that has none yet takes the name of its
// workspace as its title.
func readRecord(mod workspace.Mod, dir string) (Listing, error) {
	file := filepath.Join(dir, listingFile)
	if mod.ID == CollectionID && !files.IsFile(file) {
		return Listing{Title: mod.Descriptor.Name}, nil
	}

	return app.ReadJSON[Listing](file)
}

func loadListingRecord(mod workspace.Mod, dir, listingKey string) (Listing, error) {
	if hasRecord(mod, listingKey) {
		listing, err := readRecord(mod, dir)
		listing = toRecord(listing)
		listing.Key = listingKey
		listing.Collection = mod.ID == CollectionID
		for _, field := range []*string{&listing.Thumbnail, &listing.Archive} {
			if *field != "" && !filepath.IsAbs(*field) {
				*field = files.Join(mod.Folder, *field)
			}
		}

		return listing, err
	}

	return toRecord(Listing{
		WorkshopID:       mod.ResolveWorkshopID(),
		Title:            mod.Descriptor.Name,
		Version:          mod.Descriptor.Version,
		SupportedVersion: mod.Descriptor.SupportedVersion,
		Thumbnail:        mod.Thumbnail,
		Tags:             mod.Descriptor.Tags,
	}), nil
}

func toRecord(listing Listing) Listing {
	return Listing{
		WorkshopID:       listing.WorkshopID,
		Title:            listing.Title,
		Version:          listing.Version,
		SupportedVersion: listing.SupportedVersion,
		Thumbnail:        listing.Thumbnail,
		Tags:             append([]string{}, listing.Tags...),
		Archive:          listing.Archive,
	}
}

func loadListingFiles(dir string, listing Listing) (Listing, error) {
	var dlc string
	texts := map[string]*string{
		workspace.DescriptionFile: &listing.Description,
		changelogFile:             &listing.Changelog,
		dlcFile:                   &dlc,
	}
	for file, target := range texts {
		content, err := files.ReadOptionalText(files.Join(dir, file))
		if err != nil {
			return Listing{}, err
		}

		*target = content.Text
	}

	var err error
	listing.DLC = append([]string{}, strings.Fields(dlc)...)
	listing.Previews, err = listPreviews(dir)

	return listing, err
}

func listPreviews(dir string) ([]Preview, error) {
	children, err := os.ReadDir(files.Join(dir, previewsFolder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	previews := []Preview{}
	for _, child := range children {
		rel := path.Join(previewsFolder, child.Name())
		if child.IsDir() || rel == videosFile {
			continue
		}

		stat, err := child.Info()
		if err != nil {
			return nil, err
		}

		previews = append(previews, Preview{
			Path:  files.Join(dir, rel),
			Kind:  previewImage,
			Bytes: stat.Size(),
		})
	}

	urls, err := listVideos(dir)
	for _, videoURL := range urls {
		previews = append(previews, Preview{
			Kind:  previewVideo,
			URL:   videoURL,
			Video: toVideoID(videoURL),
		})
	}

	return previews, err
}

func listVideos(dir string) ([]string, error) {
	text, err := files.ReadOptionalText(files.Join(dir, videosFile))

	return strings.Fields(text.Text), err
}

// WriteListing writes changed listing fields (excluding gallery previews and Workshop id) to disk
// and emits [EventListingChanged].
func (s *Service) WriteListing(modID, listingKey string, listing Listing) error {
	if err := s.recordFolder(modID); err != nil {
		return err
	}

	ws, mod, current, err := s.findListing(modID, listingKey)
	if err != nil {
		return err
	}

	listing.WorkshopID = current.WorkshopID
	if err := s.writeChanges(ws, mod, current, listing); err != nil {
		return err
	}

	application.Get().Event.Emit(EventListingChanged, modID)

	return nil
}

func (s *Service) writeChanges(
	ws *workspace.Workspace, mod workspace.Mod, current, listing Listing,
) error {
	listing.Key = current.Key
	dir := resolveListingFolder(mod, listing.Key)
	if listing.Thumbnail != "" && !files.IsUnder(mod.Folder, listing.Thumbnail) {
		content, err := os.ReadFile(listing.Thumbnail)
		if err != nil {
			return err
		}

		folder := dir
		if !hasRecord(mod, listing.Key) {
			folder = files.Join(mod.Folder, ws.Game.ThumbnailFolder)
		}

		thumbnail := filepath.Join(folder, filepath.Base(listing.Thumbnail))
		if err := s.Workspace.WriteBytes(thumbnail, content); err != nil {
			return err
		}

		listing.Thumbnail = thumbnail
	}

	if err := s.writeRecord(ws, mod, current, listing); err != nil {
		return err
	}

	texts := []struct {
		file    string
		text    string
		differs bool
	}{
		{workspace.DescriptionFile, listing.Description, listing.Description != current.Description},
		{changelogFile, listing.Changelog, listing.Changelog != current.Changelog},
		{dlcFile, strings.Join(listing.DLC, "\n") + "\n", !slices.Equal(listing.DLC, current.DLC)},
	}
	for _, row := range texts {
		if !row.differs {
			continue
		}

		if err := s.writeFile(files.Join(dir, row.file), row.text); err != nil {
			return err
		}
	}

	return nil
}

func (s *Service) writeRecord(
	ws *workspace.Workspace, mod workspace.Mod, current, listing Listing,
) error {
	if reflect.DeepEqual(toRecord(listing), toRecord(current)) {
		return nil
	}

	if hasRecord(mod, listing.Key) {
		record := toRecord(listing)
		for _, field := range []*string{&record.Thumbnail, &record.Archive} {
			if rel, ok := files.ToRelativePath(mod.Folder, *field); ok {
				*field = rel
			}
		}

		content, err := json.MarshalIndent(record, "", "  ")
		if err != nil {
			return err
		}

		target := files.Join(resolveListingFolder(mod, listing.Key), listingFile)

		return s.writeFile(target, string(content)+"\n")
	}

	versions := s.listVersionTags(ws.Game.SteamAppID)
	listing.VersionTag = resolveVersionTag(versions, listing.SupportedVersion)
	mod.Descriptor.Name = listing.Title
	mod.Descriptor.Tags = toSentTags(listing)
	mod.Descriptor.WorkshopID = listing.WorkshopID
	mod.Descriptor.Version = listing.Version
	mod.Descriptor.SupportedVersion = listing.SupportedVersion
	mod.Descriptor.Thumbnail = listing.Thumbnail

	return ws.WriteDescriptor(mod.ID, mod.Descriptor)
}

func toSentTags(listing Listing) []string {
	if listing.VersionTag == "" {
		return listing.Tags
	}

	return append(slices.Clip(listing.Tags), listing.VersionTag)
}

func (s *Service) writeFile(file, text string) error {
	_, err := s.Workspace.Write(file, files.Text{Text: text, Encoding: files.EncodingUTF8})

	return err
}

// ListListings returns modID's primary listing followed by any older version listings, newest game
// version first.
func (s *Service) ListListings(modID string) ([]Listing, error) {
	_, mod, err := s.findMod(modID)
	if err != nil {
		return nil, err
	}

	children, err := os.ReadDir(files.Join(mod.Folder, workspace.WorkshopFolder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	var keys []string
	for _, child := range children {
		if isListing(mod, child.Name()) {
			keys = append(keys, child.Name())
		}
	}

	slices.SortFunc(keys, func(first, second string) int {
		return game.CompareVersions(second, first)
	})

	listings := []Listing{}
	for _, listingKey := range append([]string{""}, keys...) {
		listing, err := s.ReadListing(modID, listingKey)
		if err != nil {
			return nil, err
		}

		listings = append(listings, listing)
	}

	return listings, nil
}

// CreateListing creates an older version listing for modID backed by zipPath.
func (s *Service) CreateListing(modID, supportedVersion, zipPath string) (Listing, error) {
	ws, mod, own, err := s.findListing(modID, "")
	if err != nil {
		return Listing{}, err
	}

	listingKey, supported, err := resolveListingVersion(mod, supportedVersion)
	if err != nil {
		return Listing{}, err
	}

	src, descriptor, err := openZipArchive(ws.Game, zipPath)
	if err != nil {
		return Listing{}, err
	}

	if err := src.close(); err != nil {
		return Listing{}, err
	}

	return s.createListing(ws, mod, Listing{
		Key:              listingKey,
		Title:            own.Title + " (" + listingKey + ")",
		Version:          descriptor.Version,
		SupportedVersion: supported,
		Tags:             own.Tags,
		Thumbnail:        own.Thumbnail,
		Description:      own.Description,
		DLC:              own.DLC,
		Archive:          zipPath,
	})
}

func resolveListingVersion(
	mod workspace.Mod, version string,
) (listingKey, supported string, err error) {
	supported = strings.TrimSpace(version)
	if !listingVersionRegexp.MatchString(supported) {
		return "", "", fmt.Errorf(
			"%q is not a game version: write one such as 1.19 or 1.19.2", version,
		)
	}

	if strings.Count(supported, ".") == 1 {
		supported += ".*"
	}

	listingKey = strings.TrimSuffix(supported, ".*")
	if isListing(mod, listingKey) {
		return "", "", fmt.Errorf("the mod has a listing for game %s already", listingKey)
	}

	return listingKey, supported, nil
}

func (s *Service) createListing(
	ws *workspace.Workspace, mod workspace.Mod, listing Listing,
) (Listing, error) {
	dir := resolveListingFolder(mod, listing.Key)
	isNew := !files.IsFolder(dir)
	err := s.writeChanges(ws, mod, Listing{Key: listing.Key}, listing)
	if err == nil {
		err = s.addPreviews(dir, listing.WorkshopID, listing.Previews)
	}

	if err != nil {
		if isNew {
			err = errors.Join(err, os.RemoveAll(dir))
		}

		return Listing{}, err
	}

	application.Get().Event.Emit(EventListingChanged, mod.ID)

	return s.ReadListing(mod.ID, listing.Key)
}

// ImportListing imports an existing Steam Workshop item as an older version listing of modID,
// archiving its downloaded files to zipPath.
func (s *Service) ImportListing(modID, item, zipPath string) (Listing, error) {
	ws, mod, err := s.findMod(modID)
	if err != nil {
		return Listing{}, err
	}

	workshopID, err := toWorkshopID(item)
	if err != nil || workshopID == "" {
		return Listing{}, cmp.Or(
			err, errors.New("name the Workshop item by its id or the address of its page"),
		)
	}

	s.removeAnswer(workshopID)
	answer := s.resolveAnswer(ws, Listing{WorkshopID: workshopID})
	if answer.Reason != "" {
		return Listing{}, errors.New(answer.Reason)
	}

	snapshot, err := s.loadSnapshot(ws, workshopID)
	if err != nil {
		return Listing{}, err
	}

	descriptor, err := game.ReadDescriptor(ws.Game, snapshot.Folder)
	if err != nil {
		return Listing{}, fmt.Errorf("the item holds no descriptor of a mod: %w", err)
	}

	listingKey, supported, err := resolveListingVersion(mod, descriptor.SupportedVersion)
	if err != nil {
		return Listing{}, fmt.Errorf(
			"PMT cannot make a listing for the game version the item supports: %w", err,
		)
	}

	walked, err := game.Walk(game.Root{Folder: snapshot.Folder})
	if err == nil {
		err = writeZipArchive(zipPath, walked)
	}

	if err != nil {
		return Listing{}, err
	}

	details := answer.Steam

	return s.createListing(ws, mod, Listing{
		Key:              listingKey,
		WorkshopID:       workshopID,
		Title:            details.Title,
		Description:      details.Description,
		Tags:             toCategoryTags(s.listVersionTags(ws.Game.SteamAppID), details.Tags),
		Previews:         details.Previews,
		DLC:              details.DLC,
		Version:          descriptor.Version,
		SupportedVersion: supported,
		Archive:          zipPath,
	})
}

// LinkItem links modID's listing to the given Workshop item id or URL, or unlinks it when item is
// "".
func (s *Service) LinkItem(modID, listingKey, item string) error {
	workshopID, err := toWorkshopID(item)
	if err != nil {
		return err
	}

	if err := s.recordFolder(modID); err != nil {
		return err
	}

	ws, mod, current, err := s.findListing(modID, listingKey)
	if err != nil {
		return err
	}

	if err := s.writeWorkshopID(ws, mod, listingKey, workshopID); err != nil {
		return err
	}

	// What Steam said of the item may be the refusal of a collection where a mod is linked.
	s.removeAnswer(workshopID)
	if current.WorkshopID != workshopID {
		cacheFolder := s.Workspace.Config.Folders.Cache
		_ = removeCacheFolder(cacheFolder, resolveSnapshotPath(cacheFolder, current.WorkshopID))
	}

	application.Get().Event.Emit(EventListingChanged, modID)

	return nil
}

// writeWorkshopID writes the Workshop item of a mod's listing and nothing else of it. The
// workspace may be closed, and the files are read again, since they may have been edited.
func (s *Service) writeWorkshopID(
	ws *workspace.Workspace, mod workspace.Mod, listingKey, workshopID string,
) error {
	if mod.ID == CollectionID {
		if _, err := s.findCollection(ws); err != nil {
			return err
		}
	}

	if hasRecord(mod, listingKey) {
		dir := resolveListingFolder(mod, listingKey)
		listing, err := readRecord(mod, dir)
		if err != nil {
			return err
		}

		listing.WorkshopID = workshopID

		return app.WriteJSON(files.Join(dir, listingFile), toRecord(listing))
	}

	descriptor, err := game.ReadDescriptor(ws.Game, mod.Folder)
	if err == nil {
		descriptor.WorkshopID = workshopID
		err = ws.WriteDescriptor(mod.ID, descriptor)
	}

	return errors.Join(err, s.Workspace.UpdateRecord(ws.ID, func(record *app.Workspace) error {
		position := slices.IndexFunc(record.Mods, func(other app.Mod) bool {
			return other.ID == mod.ID
		})
		if position < 0 {
			return fmt.Errorf("the mod %s is no longer in its workspace", mod.Descriptor.Name)
		}

		record.Mods[position].WorkshopID = workshopID

		return nil
	}))
}

func toWorkshopID(item string) (string, error) {
	text := strings.TrimSpace(item)
	if parsed, err := url.Parse(text); err == nil && parsed.Query().Has("id") {
		text = parsed.Query().Get("id")
	}

	if text == "" {
		return "", nil
	}

	id, err := toItemID(text)
	if err != nil {
		return "", err
	}

	return strconv.FormatUint(id, 10), nil
}

// ListUpload returns the files included in and excluded from modID's next upload.
func (s *Service) ListUpload(modID, listingKey string) (Upload, error) {
	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return Upload{}, err
	}

	src, upload, err := s.openUpload(ws, mod, listing)
	if err != nil {
		return Upload{}, err
	}

	return upload, src.close()
}

// openUpload lists a listing's next upload and opens where its files are read from, which the
// caller closes. A collection has no files.
func (s *Service) openUpload(
	ws *workspace.Workspace, mod workspace.Mod, listing Listing,
) (uploadArchive, Upload, error) {
	if listing.Collection {
		return uploadArchive{}, Upload{}, nil
	}

	src, err := s.openArchive(ws, mod, listing)
	if err != nil {
		return uploadArchive{}, Upload{}, err
	}

	upload, err := s.buildUpload(mod, src)
	if err != nil {
		return uploadArchive{}, Upload{}, errors.Join(err, src.close())
	}

	return src, upload, nil
}

func (s *Service) buildUpload(mod workspace.Mod, src uploadArchive) (Upload, error) {
	ignoreRules, err := buildIgnoreRules(mod.Folder)
	if err != nil {
		return Upload{}, err
	}

	walked, err := src.list(mod.ID)
	if err != nil {
		return Upload{}, err
	}

	upload := Upload{
		Files:       []game.File{},
		Excluded:    make(map[string]files.IgnoreRule),
		IgnoreRules: ignoreRules,
	}
	for _, file := range walked {
		if rule, ignored := findExclusion(ignoreRules, file.RelativePath); ignored {
			upload.Excluded[file.RelativePath] = rule

			continue
		}

		stat, err := fs.Stat(src.files, file.RelativePath)
		if err != nil {
			return Upload{}, err
		}

		upload.Files = append(upload.Files, file)
		upload.Bytes += stat.Size()
	}

	return upload, nil
}

func buildIgnoreRules(modFolder string) ([]IgnoreRules, error) {
	var instructions []string
	for _, file := range app.ListAgentFiles() {
		if !strings.HasPrefix(file, ".") {
			instructions = append(instructions, file)
		}
	}

	ignoreRules := []IgnoreRules{
		{
			Name:   "PMT Defaults",
			Reason: "Files and folders that start with a dot, except " + game.MetadataFolder + ".",
			Rules:  files.ParseIgnore(".*\n!" + game.MetadataFolder + "/"),
		},
		{Name: gitignoreFile, Reason: "The mod's git ignore rules."},
		{
			Name:   "Agent Files",
			Reason: "Instruction files of coding agents.",
			Rules:  files.ParseIgnore(strings.Join(instructions, "\n")),
		},
		{Name: ignoreFile, Reason: "The mod's own rules for uploads."},
	}
	for position := range ignoreRules {
		row := &ignoreRules[position]
		if row.Rules == nil {
			file := files.Join(modFolder, row.Name)
			text, err := files.ReadOptionalText(file)
			if err != nil {
				return nil, err
			}

			row.Missing = !files.IsFile(file)
			row.Rules = files.ParseIgnore(text.Text)
		}

		for number := range row.Rules {
			row.Rules[number].File = row.Name
		}
	}

	return ignoreRules, nil
}

func findExclusion(ignoreRules []IgnoreRules, rel string) (files.IgnoreRule, bool) {
	for _, row := range ignoreRules {
		if rule, ignored := row.Rules.Find(rel, false); ignored {
			return rule, true
		}
	}

	return files.IgnoreRule{}, false
}

func (s *Service) openArchive(
	ws *workspace.Workspace, mod workspace.Mod, listing Listing,
) (uploadArchive, error) {
	if listing.Key == "" {
		return uploadArchive{files: os.DirFS(mod.Folder), root: mod.Folder}, nil
	}

	if listing.Archive == "" {
		return uploadArchive{}, fmt.Errorf(
			"the listing for game %s names no zip to take its files from", listing.Key,
		)
	}

	src, descriptor, err := openZipArchive(ws.Game, listing.Archive)
	if err != nil {
		return uploadArchive{}, err
	}

	descriptor.Name = listing.Title
	descriptor.Version = listing.Version
	descriptor.SupportedVersion = listing.SupportedVersion
	descriptor.WorkshopID = listing.WorkshopID
	text := files.DecodeText(src.text)
	text.Text, err = game.EncodeDescriptor(src.descriptor, text.Text, descriptor)
	if err != nil {
		return uploadArchive{}, errors.Join(err, src.close())
	}

	src.text = text.Encode()

	return src, nil
}

func openZipArchive(
	row *game.Game, zipPath string,
) (uploadArchive, game.Descriptor, error) {
	archive, err := zip.OpenReader(zipPath)
	if err != nil {
		return uploadArchive{}, game.Descriptor{}, err
	}

	folder, err := fs.Sub(&archive.Reader, cmp.Or(files.FindZipFolder(&archive.Reader), "."))
	src := uploadArchive{
		files:      folder,
		root:       zipPath,
		descriptor: row.Descriptor,
		archive:    archive,
	}
	if err == nil {
		src.text, err = fs.ReadFile(folder, row.Descriptor)
	}

	var descriptor game.Descriptor
	if err == nil {
		descriptor, err = game.ParseDescriptor(row.Descriptor, files.DecodeText(src.text).Text)
	}

	if err != nil {
		return uploadArchive{}, game.Descriptor{}, errors.Join(
			fmt.Errorf("the zip holds no descriptor of a mod: %w", err), archive.Close(),
		)
	}

	return src, descriptor, nil
}

func (a uploadArchive) list(origin string) ([]game.File, error) {
	if a.archive == nil {
		return game.Walk(game.Root{Folder: a.root, Origin: origin})
	}

	var list []game.File
	err := fs.WalkDir(a.files, ".", func(rel string, child fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err

		case child.IsDir() && rel != "." && game.IsHiddenDir(child.Name()):
			return fs.SkipDir

		case !child.IsDir():
			filePath := files.Join(a.root, rel)
			list = append(list, game.File{
				Path:         filePath,
				FoldedPath:   files.FoldPath(filePath),
				RelativePath: rel,
				Origin:       origin,
				Format:       game.Classify(rel),
			})
		}

		return nil
	})
	slices.SortFunc(list, func(first, second game.File) int {
		return strings.Compare(first.RelativePath, second.RelativePath)
	})

	return list, err
}

func (a uploadArchive) hashCacheKey(file game.File) string {
	stat, err := fs.Stat(a.files, file.RelativePath)
	if err != nil || file.RelativePath == a.descriptor {
		return ""
	}

	return fmt.Sprintf("%s %d %d", file.Path, stat.Size(), stat.ModTime().UnixNano())
}

func (a uploadArchive) open(rel string) (io.ReadCloser, error) {
	if rel == a.descriptor {
		return io.NopCloser(bytes.NewReader(a.text)), nil
	}

	return a.files.Open(rel)
}

func (a uploadArchive) readOptionalText(rel string) (files.Text, error) {
	if a.archive == nil {
		return files.ReadOptionalText(files.Join(a.root, rel))
	}

	file, err := a.open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return files.Text{}, nil
	}

	if err != nil {
		return files.Text{}, err
	}
	defer func() { _ = file.Close() }()

	content, err := io.ReadAll(file)

	return files.DecodeText(content), err
}

func (a uploadArchive) close() error {
	if a.archive == nil {
		return nil
	}

	return a.archive.Close()
}

// ExportDescription writes text as UTF-8 to target.
func (s *Service) ExportDescription(target, text string) error {
	return files.WriteText(target, files.Text{Text: text, Encoding: files.EncodingUTF8})
}

// WriteZip packages modID's primary next-upload files into a zip archive at target.
func (s *Service) WriteZip(modID, target string) error {
	upload, err := s.ListUpload(modID, "")
	if err != nil {
		return err
	}

	return writeZipArchive(target, upload.Files)
}

func writeZipArchive(target string, list []game.File) error {
	zipFile, err := os.Create(target)
	if err != nil {
		return err
	}

	archive := zip.NewWriter(zipFile)
	for _, file := range list {
		if err = writeZipFile(archive, file); err != nil {
			break
		}
	}

	if err = errors.Join(err, archive.Close(), zipFile.Close()); err != nil {
		return errors.Join(err, os.Remove(target))
	}

	return nil
}

func writeZipFile(archive *zip.Writer, file game.File) error {
	stat, err := os.Stat(file.Path)
	if err != nil {
		return err
	}

	header, err := zip.FileInfoHeader(stat)
	if err != nil {
		return err
	}

	header.Name = file.RelativePath
	header.Method = zip.Deflate

	writer, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}

	content, err := os.ReadFile(file.Path)
	if err != nil {
		return err
	}

	_, err = writer.Write(content)

	return err
}

// WriteIgnore writes modID's custom .workshop-ignore rules.
func (s *Service) WriteIgnore(modID, text string) error {
	_, mod, err := s.findMod(modID)
	if err != nil {
		return err
	}

	return s.writeFile(files.Join(mod.Folder, ignoreFile), text)
}

// ReadIgnore reads modID's custom .workshop-ignore rules, returning "" if absent.
func (s *Service) ReadIgnore(modID string) (string, error) {
	_, mod, err := s.findMod(modID)
	if err != nil {
		return "", err
	}

	text, err := files.ReadOptionalText(files.Join(mod.Folder, ignoreFile))

	return text.Text, err
}
