package patchcenter

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
)

const (
	headTimeout = 30 * time.Second
	zipTimeout  = 5 * time.Minute
	fileLimit   = 64 << 20
)

type archive map[string]*zip.File

var (
	otherFolders = []string{"documentation", "current_docs", "image", "script"}
	gitStatuses  = map[string]schema.Status{
		"M": schema.StatusChanged,
		"A": schema.StatusAdded,
		"D": schema.StatusRemoved,
	}
	changedLine = regexp.MustCompile(`^ - \*\*([A-Z])\*\* (.+)$`)
)

func fetchHead(ctx context.Context, client *fetch.Client, digests string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, headTimeout)
	defer cancel()

	body, err := client.Fetch(ctx, "https://api.github.com/repos/"+digests+"/commits/HEAD", nil)
	if err != nil {
		return "", err
	}

	var commit struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(body, &commit); err != nil || commit.SHA == "" {
		return "", errors.Join(fmt.Errorf("GitHub gave no commit for %s", digests), err)
	}

	return commit.SHA, nil
}

func fetchArchive(
	ctx context.Context, client *fetch.Client, digests string,
) (archive, error) {
	ctx, cancel := context.WithTimeout(ctx, zipTimeout)
	defer cancel()

	body, err := client.Fetch(ctx, "https://codeload.github.com/"+digests+"/zip/HEAD", nil)
	if err != nil {
		return nil, err
	}

	reader, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("the zip of %s does not open: %w", digests, err)
	}

	top := files.FindZipFolder(reader)
	if top == "" {
		return nil, fmt.Errorf("the zip of %s has no single folder of files", digests)
	}

	contents := make(archive, len(reader.File))
	for _, entry := range reader.File {
		if !entry.FileInfo().IsDir() {
			contents[strings.TrimPrefix(entry.Name, top+"/")] = entry
		}
	}

	return contents, nil
}

func (a archive) read(file string) ([]byte, error) {
	entry, ok := a[file]
	if !ok {
		return nil, fmt.Errorf("the digest has no %s", file)
	}

	reader, err := entry.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	content, err := io.ReadAll(io.LimitReader(reader, fileLimit+1))
	if err = errors.Join(err, reader.Close()); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	if len(content) > fileLimit {
		return nil, fmt.Errorf("%s is over %d bytes", file, fileLimit)
	}

	return content, nil
}

func (a archive) listFolder(folder string) []string {
	var listing []string
	for file := range a {
		if path.Dir(file) == folder {
			listing = append(listing, path.Base(file))
		}
	}

	slices.Sort(listing)

	return listing
}

func readArchive(
	source archive,
	digests string,
	language *lang.Schema,
	installs []string,
) (patch.Patches, map[string]*schema.Dumps, error) {
	var patches patch.Patches
	var skipped error
	var baseDumps *schema.Dumps
	installDumps := make(map[string]*schema.Dumps)
	latest := make(map[string][]byte)

	for _, folder := range source.listVersions() {
		version := path.Base(folder)
		skipped = errors.Join(skipped, source.readDumps(folder, latest))
		dumps := schema.ParseDumps(latest)
		dumps.Version = version

		gameFiles, filesErr := readGameFiles(source, folder)
		articles, renames, notesErr := readArticles(source, digests, folder, language)
		skipped = errors.Join(skipped, filesErr, notesErr)
		gamePatch := patch.Patch{
			Version:    version,
			Base:       patches.ResolveBase(version),
			GameFiles:  gameFiles,
			KeyRenames: renames,
			Articles:   articles,
		}
		if gamePatch.Base != "" {
			gamePatch.DumpChanges = schema.CompareDumps(baseDumps, dumps, language)
		}

		for _, install := range installs {
			if game.IsInstalled(version, install) {
				installDumps[install] = toShipped(dumps)
			}
		}

		if !game.IsBeta(version) {
			baseDumps = dumps
		}

		patches = append(patches, gamePatch)
	}

	return patches, installDumps, skipped
}

func (a archive) listVersions() []string {
	var folders []string
	for file := range a {
		folder := path.Dir(file)
		top, _, _ := strings.Cut(folder, "/")
		if path.Base(file) == discordFile && !slices.Contains(otherFolders, top) {
			folders = append(folders, folder)
		}
	}

	slices.SortFunc(folders, func(first, second string) int {
		return game.CompareVersions(path.Base(first), path.Base(second))
	})

	return folders
}

func (a archive) readDumps(folder string, latest map[string][]byte) error {
	var skipped error
	for _, file := range a.listFolder(folder + "/docs") {
		if !schema.IsDumpFile(file) {
			continue
		}

		content, err := a.read(folder + "/docs/" + file)
		if err != nil {
			skipped = errors.Join(skipped, err)

			continue
		}

		latest[file] = content
	}

	return skipped
}

func toShipped(dumps *schema.Dumps) *schema.Dumps {
	for position := range dumps.Symbols {
		dumps.Symbols[position].Path = ""
		dumps.Symbols[position].Line = 0
	}

	return dumps
}

func readGameFiles(source archive, folder string) ([]patch.GameFile, error) {
	file := folder + "/changes_files.md"
	if _, ok := source[file]; !ok {
		return nil, nil
	}

	content, err := source.read(file)
	if err != nil {
		return nil, err
	}

	var changed []patch.GameFile
	for line := range strings.Lines(files.DecodeText(content).Text) {
		match := changedLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if match == nil {
			continue
		}

		rel, inGame := strings.CutPrefix(match[2], "game/")
		if status, known := gitStatuses[match[1]]; inGame && known {
			changed = append(changed, patch.GameFile{RelativePath: rel, Status: status})
		}
	}

	slices.SortFunc(changed, patch.CompareFiles)

	return changed, nil
}
