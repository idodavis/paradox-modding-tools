package app

import (
	"context"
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
	"golang.org/x/mod/semver"
	"golang.org/x/net/html"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/markup"
)

// Release is one published release of PMT, with its notes rendered as safe HTML.
type Release struct {
	Version string    `json:"version"`
	Date    time.Time `json:"date"`

	// Notes holds a heading with ID for the release version followed by its sanitized notes.
	ID    string `json:"id"`
	Notes string `json:"notes"`

	Running bool `json:"running"`
	Older   bool `json:"older"`

	// Installable is false for a release older than firstInstallable, whose archive the updater
	// cannot install, and for every release in a dev build.
	Installable bool `json:"installable"`
}

type publishedRelease struct {
	Tag        string           `json:"tag_name"`
	Body       string           `json:"body"`
	Address    string           `json:"html_url"`
	Published  time.Time        `json:"published_at"`
	Draft      bool             `json:"draft"`
	Prerelease bool             `json:"prerelease"`
	Assets     []publishedAsset `json:"assets"`
}

type publishedAsset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"browser_download_url"`
}

type releaseSource struct {
	*github.Provider
	client  *fetch.Client
	version string
	refusal error
}

const (
	repository    = "idodavis/paradox-modding-tools"
	releasesURL   = "https://api.github.com/repos/" + repository + "/releases"
	checksumAsset = "SHA256SUMS"
)

var errRateLimited = errors.New(
	"GitHub takes no more requests from this network for now. Try again within the hour",
)

// Check returns the release to install, or nil when none is newer than the running version.
func (r *releaseSource) Check(ctx context.Context, request updater.CheckRequest) (*updater.Release, error) {
	verify := r.Provider.Check
	if r.version != "" {
		verify = r.find
	}

	release, err := verify(ctx, request)
	if err != nil && strings.Contains(err.Error(), "rate limit") {
		// Wails gives GitHub's whole answer as the error's text.
		err = errRateLimited
	}

	r.refusal = err

	return release, err
}

func (r *releaseSource) find(ctx context.Context, request updater.CheckRequest) (*updater.Release, error) {
	const assetURLKey = "github.asset.url"

	published, err := fetchJSON[publishedRelease](ctx, r.client, releasesURL+"/tags/v"+r.version)
	if err != nil {
		return nil, err
	}

	assets := make([]github.ReleaseAsset, len(published.Assets))
	for position, asset := range published.Assets {
		assets[position] = github.ReleaseAsset{Name: asset.Name, Size: asset.Size, URL: asset.URL}
	}

	position := github.DefaultAssetMatcher(request, assets)
	if position < 0 {
		return nil, fmt.Errorf("%s has no file for %s/%s", r.version, request.Platform, request.Arch)
	}

	asset := published.Assets[position]
	digest, err := lookupDigest(ctx, r.client, published.Assets, asset.Name)
	if err != nil {
		return nil, err
	}

	return &updater.Release{
		Version:      r.version,
		Notes:        published.Body,
		PublishedAt:  published.Published,
		Artifact:     updater.Artifact{Filename: asset.Name, Size: asset.Size},
		Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
		Metadata:     map[string]any{assetURLKey: asset.URL},
	}, nil
}

func (s *Service) startUpdater() error {
	provider, err := github.New(github.Config{Repository: repository, ChecksumAsset: checksumAsset})
	if err != nil {
		return err
	}

	s.source = &releaseSource{Provider: provider, client: s.Client}
	pmt := application.Get()
	err = pmt.Updater.Init(updater.Config{
		CurrentVersion: s.Build,
		Providers:      []updater.Provider{s.source},
	})
	if err != nil {
		return err
	}

	pmt.Updater.SkipVersion(s.Config.Config().Skipped)

	return nil
}

// CheckUpdate asks GitHub for a newer release and returns its version, or "" when none is offered.
func (s *Service) CheckUpdate() (string, error) {
	s.updating.Lock()
	defer s.updating.Unlock()

	release, err := s.verifyRelease()
	if err != nil || release == nil {
		return "", err
	}

	return release.Version, nil
}

func (s *Service) verifyRelease() (*updater.Release, error) {
	if s.Build == DevBuild {
		return nil, nil
	}

	release, err := application.Get().Updater.Check(context.Background())
	if err != nil && s.source.refusal != nil {
		return nil, s.source.refusal
	}

	return release, err
}

// ApplyUpdate downloads the newer release, which [Service.RestartToInstall] installs.
func (s *Service) ApplyUpdate() error {
	s.updating.Lock()
	defer s.updating.Unlock()

	release, err := s.verifyRelease()
	if err != nil {
		return err
	}

	if release == nil {
		return errors.New("no update is available")
	}

	return s.download(release.Version)
}

// InstallRelease downloads a release, newer or older than the running one, which
// [Service.RestartToInstall] installs.
func (s *Service) InstallRelease(version string) error {
	if s.Build == DevBuild {
		return errors.New("a dev build installs no release; build or download one instead")
	}

	if version == s.running() {
		return fmt.Errorf("%s is the version running", version)
	}

	s.updating.Lock()
	defer s.updating.Unlock()

	s.source.version = version
	defer func() { s.source.version = "" }()

	pmt := application.Get()
	skipped := pmt.Updater.SkippedVersion()
	pmt.Updater.SkipVersion("")
	defer pmt.Updater.SkipVersion(skipped)

	release, err := s.verifyRelease()
	if err != nil {
		return err
	}

	if release == nil {
		return fmt.Errorf("%s is not offered", version)
	}

	return s.download(version)
}

// download downloads the release that was verified last. The caller holds updating.
func (s *Service) download(version string) error {
	// Wails drops an earlier download first.
	s.downloaded = ""
	job := Job{Kind: JobRelease, Title: "PMT " + version}
	err := s.Jobs.Run(job, func(report func(step string, percent int)) error {
		pmt := application.Get()
		stop := pmt.Event.On(updater.EventDownloadProgress, func(event *application.CustomEvent) {
			if progress, ok := event.Data.(updater.Progress); ok && progress.Total > 0 {
				report("Downloading", int(100*progress.Written/progress.Total))
			}
		})
		defer stop()

		return pmt.Updater.DownloadAndInstall(context.Background())
	})
	if err != nil {
		return err
	}

	s.downloaded = version

	return nil
}

// RestartToInstall restarts PMT into the release downloaded last. After an older one, update
// checks pass over the version running now.
func (s *Service) RestartToInstall() error {
	s.updating.Lock()
	defer s.updating.Unlock()

	if s.downloaded == "" {
		return errors.New("no release is downloaded")
	}

	if running := s.running(); isOlder(s.downloaded, running) {
		err := s.Config.Update("settings", func(config *Config) error {
			config.Skipped = running

			return nil
		})
		if err != nil {
			return err
		}
	}

	return application.Get().Updater.Restart(context.Background())
}

// ListReleases returns the published releases of PMT, newest first, with their notes.
func (s *Service) ListReleases() ([]Release, error) {
	const (
		pageSize         = 100
		firstRelease     = "0.5.0"
		firstInstallable = "0.5.2"
	)

	running := s.running()
	ctx := context.Background()

	var releases []Release
	for page := 1; ; page++ {
		address := fmt.Sprintf("%s?per_page=%d&page=%d", releasesURL, pageSize, page)
		batch, err := fetchJSON[[]publishedRelease](ctx, s.Client, address)
		if err != nil {
			return nil, err
		}

		for _, published := range batch {
			version := strings.TrimPrefix(published.Tag, "v")
			if published.Draft || published.Prerelease || semver.Compare("v"+version, "v"+firstRelease) < 0 {
				continue
			}

			id := "release-" + version
			article, _ := markup.ParseMarkdown(published.Body, markup.ArticleOptions{
				Address:         published.Address,
				TopHeadingLevel: 3,
				IDPrefix:        id + "-",
			})
			heading := `<h2 id="` + html.EscapeString(id) + `">` + html.EscapeString(version) + "</h2>"
			releases = append(releases, Release{
				Version:     version,
				Date:        published.Published,
				ID:          id,
				Notes:       heading + article.HTML,
				Running:     version == running,
				Older:       isOlder(version, running),
				Installable: s.Build != DevBuild && semver.Compare("v"+version, "v"+firstInstallable) >= 0,
			})
		}

		if len(batch) < pageSize {
			break
		}
	}

	return releases, nil
}

func (s *Service) running() string {
	return strings.TrimPrefix(s.Build, "v")
}

func fetchJSON[T any](ctx context.Context, client *fetch.Client, address string) (T, error) {
	var value T

	answer, err := client.FetchKept(ctx, address, 0)
	if err != nil {
		return value, err
	}

	err = json.Unmarshal(answer.Content, &value)

	return value, err
}

func isOlder(version, running string) bool {
	return semver.Compare("v"+version, "v"+running) < 0
}

func lookupDigest(
	ctx context.Context, client *fetch.Client, assets []publishedAsset, name string,
) ([]byte, error) {
	position := slices.IndexFunc(assets, func(asset publishedAsset) bool {
		return asset.Name == checksumAsset
	})
	if position < 0 {
		return nil, fmt.Errorf("the release has no %s", checksumAsset)
	}

	listing, err := client.Fetch(ctx, assets[position].URL, nil)
	if err != nil {
		return nil, err
	}

	for line := range strings.SplitSeq(string(listing), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return hex.DecodeString(fields[0])
		}
	}

	return nil, fmt.Errorf("%s has no line for %s", checksumAsset, name)
}
