package bottle

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"

	"github.com/jigsmiths/brw/internal/api"
)

// The download strategies of the custom_download_strategy.rb that GoReleaser
// taps carry in lib/. brw knows them by class name and does not run the file.
const (
	GitHubPrivateRepo    = "GitHubPrivateRepositoryDownloadStrategy"
	GitHubPrivateRelease = "GitHubPrivateRepositoryReleaseDownloadStrategy"
)

var (
	githubAPI = "https://api.github.com"
	githubWeb = "https://github.com"

	githubRepoURL    = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/(\S+)`)
	githubReleaseURL = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/releases/download/([^/]+)/(\S+)`)
)

// downloadFailed words an error as brew's CurlDownloadStrategyError does.
func downloadFailed(msg string) error { return errors.New("Download failed: " + msg) } //nolint:staticcheck // brew's wording

// FetchPrivateSource fetches a formula's source from a private GitHub repo
// with HOMEBREW_GITHUB_API_TOKEN, as the tap strategy class named strategy does.
func (f *Fetcher) FetchPrivateSource(ctx context.Context, strategy, name, version, url, sha256 string) (string, error) {
	if sha256 == "" {
		return "", fmt.Errorf("%s has no checksum to verify", url)
	}
	var m []string
	switch strategy {
	case GitHubPrivateRepo:
		if m = githubRepoURL.FindStringSubmatch(url); m == nil {
			return "", downloadFailed("Invalid url pattern for GitHub Repository.")
		}
	case GitHubPrivateRelease:
		if m = githubReleaseURL.FindStringSubmatch(url); m == nil {
			return "", downloadFailed("Invalid url pattern for GitHub Release.")
		}
	default:
		return "", fmt.Errorf("unknown download strategy %s", strategy)
	}
	owner, repo := m[1], m[2]
	token := os.Getenv("HOMEBREW_GITHUB_API_TOKEN")
	if token == "" {
		return "", downloadFailed("Environmental variable HOMEBREW_GITHUB_API_TOKEN is required.")
	}
	if err := f.githubAPIGet(ctx, token, "/repos/"+owner+"/"+repo, nil); err != nil {
		if errors.Is(err, errNotFound) {
			return "", downloadFailed("HOMEBREW_GITHUB_API_TOKEN can not access the repository: " + owner + "/" + repo + "\n" +
				"This token may not have permission to access the repository or the url of formula may be incorrect.")
		}
		return "", err
	}

	path := f.sourcePath(name, version, url)
	if verified(path, sha256) {
		return path, nil
	}
	if err := os.MkdirAll(f.Dir, 0o755); err != nil { //fsx:allow download cache
		return "", err
	}
	hdr := http.Header{}
	var from string
	if strategy == GitHubPrivateRepo {
		from = githubWeb + "/" + owner + "/" + repo + "/" + m[3]
		// brew puts the token in the URL's userinfo, which curl sends as basic auth
		hdr.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(token+":")))
	} else {
		id, err := f.releaseAssetID(ctx, token, owner, repo, m[3], m[4])
		if err != nil {
			return "", err
		}
		from = githubAPI + "/repos/" + owner + "/" + repo + "/releases/assets/" + strconv.FormatInt(id, 10)
		hdr.Set("Accept", "application/octet-stream")
		hdr.Set("Authorization", "token "+token)
	}
	return path, f.downloadWith(ctx, name+" ("+version+")", api.BottleFile{URL: from, SHA256: sha256}, path, verify, hdr)
}

func (f *Fetcher) releaseAssetID(ctx context.Context, token, owner, repo, tag, filename string) (int64, error) {
	var release struct {
		Assets []struct {
			Name string `json:"name"`
			ID   int64  `json:"id"`
		} `json:"assets"`
	}
	if err := f.githubAPIGet(ctx, token, "/repos/"+owner+"/"+repo+"/releases/tags/"+tag, &release); err != nil {
		return 0, err
	}
	for _, a := range release.Assets {
		if a.Name == filename {
			return a.ID, nil
		}
	}
	return 0, downloadFailed("Asset file not found.")
}

var errNotFound = errors.New("not found")

func (f *Fetcher) githubAPIGet(ctx context.Context, token, path string, into any) error {
	hdr := http.Header{}
	hdr.Set("Accept", "application/vnd.github+json")
	hdr.Set("Authorization", "token "+token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+path, nil)
	if err != nil {
		return err
	}
	req.Header = hdr
	resp, err := f.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("GET %s: %w", githubAPI+path, errNotFound)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("GET %s: %s", githubAPI+path, resp.Status)
	case into == nil:
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(into)
}
