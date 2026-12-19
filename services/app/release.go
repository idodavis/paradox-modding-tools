package app

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/markup"
)

// repository is PMT's own on GitHub, which has its releases and its tracker.
const repository = "idodavis/paradox-modding-tools"

// sumsName is the file of a release that lists the SHA-256 of each of its other files.
const sumsName = "SHA256SUMS"

// A Release is one published version of PMT.
type Release struct {
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"publishedAt"`

	// Notes are the release's notes, their headings below one of the version that the frontend
	// draws.
	Notes markup.Article `json:"notes"`

	IsRunning bool `json:"isRunning"`
	IsOlder   bool `json:"isOlder"`

	// CanInstall is false for a release that PMT's updater cannot install.
	CanInstall bool `json:"canInstall"`
}

// A publishedRelease is a release as GitHub describes it.
type publishedRelease struct {
	Tag          string           `json:"tag_name"`
	Body         string           `json:"body"`
	Address      string           `json:"html_url"`
	PublishedAt  time.Time        `json:"published_at"`
	IsDraft      bool             `json:"draft"`
	IsPrerelease bool             `json:"prerelease"`
	Assets       []publishedAsset `json:"assets"`

	// Version is the tag without its v, which GitHub does not give.
	Version install.Version `json:"-"`
}

type publishedAsset struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Address string `json:"browser_download_url"`
}

// A releaseSource is the one provider of Wails's updater. It offers the release the user picked,
// and else the newest one where that is newer than the one that runs. GitHub's own provider
// downloads the file.
type releaseSource struct {
	*github.Provider
	client *fetch.Client

	// picked is the version the user picked, and "" for the newest.
	picked string

	// refusal is why the last Check offered nothing, which says it better than the updater's own
	// error, and nil where it offered one or there was none to offer.
	refusal error
}

// Check returns the release to install with this system's file and its sum, and nil where the
// newest one is no newer than the one that runs.
func (r *releaseSource) Check(ctx context.Context, request updater.CheckRequest) (*updater.Release, error) {
	offered, err := r.findOffered(ctx, request)
	r.refusal = err

	return offered, err
}

func (r *releaseSource) findOffered(ctx context.Context, request updater.CheckRequest) (*updater.Release, error) {
	published, err := listPublished(ctx, r.client)
	if err != nil {
		return nil, err
	}

	position := 0
	if r.picked != "" {
		position = slices.IndexFunc(published, func(other publishedRelease) bool { return other.Version.String() == r.picked })
	}
	switch {
	case position < 0:
		return nil, fmt.Errorf("%s is not offered", r.picked)
	case len(published) == 0:
		return nil, nil
	case r.picked == "" && published[0].Version.Compare(install.ParseVersion(request.CurrentVersion)) <= 0:
		return nil, nil
	}

	offered := published[position]
	assets := make([]github.ReleaseAsset, len(offered.Assets))
	for assetPosition, asset := range offered.Assets {
		assets[assetPosition] = github.ReleaseAsset{Name: asset.Name, Size: asset.Size, URL: asset.Address}
	}

	filePosition := github.DefaultAssetMatcher(request, assets)
	sumsPosition := slices.IndexFunc(assets, func(asset github.ReleaseAsset) bool { return asset.Name == sumsName })
	switch {
	case filePosition < 0:
		return nil, fmt.Errorf("%s has no file for %s/%s", offered.Version, request.Platform, request.Arch)
	case sumsPosition < 0:
		return nil, fmt.Errorf("the release has no %s", sumsName)
	}

	file := assets[filePosition]
	sums, err := r.client.Fetch(ctx, assets[sumsPosition].URL, nil)
	if err != nil {
		return nil, err
	}

	for line := range strings.Lines(string(sums)) {
		// A line is a sum and its file's name, which has a * before it where the sum is of the
		// file's bytes as they are.
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != file.Name {
			continue
		}

		digest, err := hex.DecodeString(fields[0])
		if err != nil {
			return nil, err
		}

		// The address is where GitHub's provider finds the file to download.
		return &updater.Release{
			Version:      offered.Version.String(),
			Notes:        offered.Body,
			PublishedAt:  offered.PublishedAt,
			Artifact:     updater.Artifact{Filename: file.Name, Size: file.Size},
			Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
			Metadata:     map[string]any{"github.asset.url": file.URL},
		}, nil
	}

	return nil, fmt.Errorf("%s has no line for %s", sumsName, file.Name)
}

// ListReleases returns the releases of PMT, the newest first, each with its notes as an article.
// It asks GitHub only for what has changed since it last asked.
func (s *Service) ListReleases() ([]Release, error) {
	// The first release whose zip holds the program alone, which is all the updater can install.
	firstInstallable := install.ParseVersion("0.5.2")

	published, err := listPublished(s.app.Context(), s.client)
	if err != nil {
		return nil, err
	}

	running := install.ParseVersion(s.version)
	releases := make([]Release, len(published))
	for position, release := range published {
		notes, err := markup.ParseMarkdown(release.Body, markup.ArticleOptions{
			Address: release.Address, TopHeadingLevel: 3, IDPrefix: "release-" + release.Version.String() + "-",
		})
		if err != nil {
			return nil, err
		}

		order := release.Version.Compare(running)
		releases[position] = Release{
			Version: release.Version.String(), PublishedAt: release.PublishedAt, Notes: notes,
			IsRunning: order == 0, IsOlder: order < 0, CanInstall: release.Version.Compare(firstInstallable) >= 0,
		}
	}

	return releases, nil
}

// FindUpdate asks GitHub for a release newer than the one that runs and returns its version, or
// "" where there is none. A dev build is no release, so it never asks. A release the user went
// back from is offered no more.
func (s *Service) FindUpdate() (string, error) {
	if s.source == nil {
		return "", nil
	}

	s.updating.Lock()
	defer s.updating.Unlock()

	update, err := s.checkUpdater(s.app.Context())
	if err != nil || update == nil {
		return "", err
	}

	return update.Version, nil
}

// InstallRelease installs a release, newer or older than the one that runs, as a job, and starts
// PMT again in it. Going back to an older one passes the one that runs by, which is then offered
// no more until a newer one is out. It is an error in a dev build, for the release that runs, and
// where the release has no file for this system or no sum of it.
func (s *Service) InstallRelease(version string) error {
	if s.source == nil {
		return errors.New("a dev build installs no release; build or download one instead")
	}

	order := install.ParseVersion(version).Compare(install.ParseVersion(s.version))
	if order == 0 {
		return fmt.Errorf("%s is the version running", version)
	}

	s.updating.Lock()
	defer s.updating.Unlock()

	s.source.picked = version
	defer func() { s.source.picked = "" }()

	// A check offers no release the user passed by, and that one may be picked here.
	passed := s.app.Updater.SkippedVersion()
	s.app.Updater.SkipVersion("")
	defer s.app.Updater.SkipVersion(passed)

	job := JobProgress{Title: "Installing PMT " + version, CanStop: true}
	err := s.jobs.Run(s.app.Context(), job, func(ctx context.Context, report func(description string, percent int)) error {
		stop := s.app.Event.On(updater.EventDownloadProgress, func(event *application.CustomEvent) {
			if progress, ok := event.Data.(updater.Progress); ok && progress.Total > 0 {
				report("Downloading", int(progress.Written*100/progress.Total))
			}
		})
		defer stop()

		report("Asking GitHub", -1)
		if _, err := s.checkUpdater(ctx); err != nil {
			return err
		}
		if err := s.app.Updater.DownloadAndInstall(ctx); err != nil {
			return err
		}

		if order < 0 {
			err := s.config.Edit("", func(config *Config) error {
				config.PassedRelease = s.version

				return nil
			})
			if err != nil {
				return err
			}
		}

		return s.app.Updater.Restart(ctx)
	})
	if IsStopped(err) {
		return nil
	}

	return err
}

// startUpdater points Wails's updater at PMT's releases, but for the one the user passed by. A
// dev build has none.
func (s *Service) startUpdater() error {
	if s.version == DevVersion {
		return nil
	}

	publicKey, err := base64.StdEncoding.DecodeString(s.publicKey)
	if err != nil {
		return fmt.Errorf("the public key of this build: %w", err)
	}
	provider, err := github.New(github.Config{Repository: repository})
	if err != nil {
		return err
	}

	source := &releaseSource{Provider: provider, client: s.client}
	err = s.app.Updater.Init(updater.Config{
		CurrentVersion: s.version, Providers: []updater.Provider{source}, PublicKey: publicKey,
	})
	if err != nil {
		return err
	}

	s.source = source
	s.app.Updater.SkipVersion(s.config.Config().PassedRelease)

	return nil
}

// checkUpdater asks the updater for the release the source offers, which is then the one it
// installs. Its error is the source's own.
func (s *Service) checkUpdater(ctx context.Context) (*updater.Release, error) {
	offered, err := s.app.Updater.Check(ctx)
	if err != nil && s.source.refusal != nil {
		return nil, s.source.refusal
	}

	return offered, err
}

// listPublished returns PMT's releases as GitHub lists them, the newest first, without the drafts,
// the prereleases and what came before PMT's first release. An answer that has not changed is the
// one PMT kept.
func listPublished(ctx context.Context, client *fetch.Client) ([]publishedRelease, error) {
	const pageSize = 100
	firstRelease := install.ParseVersion("0.5.0")

	var published []publishedRelease
	for page := 1; ; page++ {
		address := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d&page=%d", repository, pageSize, page)
		answer, err := client.FetchKept(ctx, address, 0)
		if err != nil {
			return nil, err
		}

		var listed []publishedRelease
		if err := json.Unmarshal(answer.Content, &listed); err != nil {
			return nil, err
		}

		for _, release := range listed {
			release.Version = install.ParseVersion(strings.TrimPrefix(release.Tag, "v"))
			if !release.IsDraft && !release.IsPrerelease && release.Version.Compare(firstRelease) >= 0 {
				published = append(published, release)
			}
		}

		if len(listed) < pageSize {
			return published, nil
		}
	}
}
