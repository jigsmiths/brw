package bottle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const privateBody = "private bytes"

// fakeGitHub plays api.github.com and github.com for a private repo o/r
// that only the token "secret" can read.
func fakeGitHub(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		user, _, basic := req.BasicAuth()
		authed := req.Header.Get("Authorization") == "token secret" || basic && user == "secret"
		if !authed || !strings.HasPrefix(req.URL.Path, "/o/r/") && !strings.HasPrefix(req.URL.Path, "/repos/o/r") {
			http.NotFound(w, req)
			return
		}
		switch req.URL.Path {
		case "/repos/o/r":
			_, _ = w.Write([]byte(`{"full_name":"o/r"}`))
		case "/repos/o/r/releases/tags/v1":
			_, _ = w.Write([]byte(`{"assets":[{"name":"other.tar.gz","id":6},{"name":"tool.tar.gz","id":7}]}`))
		case "/repos/o/r/releases/assets/7":
			if req.Header.Get("Accept") != "application/octet-stream" {
				_, _ = w.Write([]byte(`{"metadata":true}`))
				return
			}
			_, _ = w.Write([]byte(privateBody))
		case "/o/r/archive/v1.tar.gz":
			_, _ = w.Write([]byte(privateBody))
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	api, web := githubAPI, githubWeb
	githubAPI, githubWeb = srv.URL, srv.URL
	t.Cleanup(func() { githubAPI, githubWeb = api, web })
}

func privateSum() string {
	sum := sha256.Sum256([]byte(privateBody))
	return hex.EncodeToString(sum[:])
}

func TestFetchPrivateSourceDownloadsAReleaseAsset(t *testing.T) {
	fakeGitHub(t)
	t.Setenv("HOMEBREW_GITHUB_API_TOKEN", "secret")
	path, err := fetcher(t).FetchPrivateSource(context.Background(), GitHubPrivateRelease, "tool", "1.0",
		"https://github.com/o/r/releases/download/v1/tool.tar.gz", privateSum())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != privateBody || filepath.Base(path) != "tool--1.0--tool.tar.gz" {
		t.Errorf("%s: %q, %v", path, got, err)
	}
}

func TestFetchPrivateSourceDownloadsFromARepo(t *testing.T) {
	fakeGitHub(t)
	t.Setenv("HOMEBREW_GITHUB_API_TOKEN", "secret")
	path, err := fetcher(t).FetchPrivateSource(context.Background(), GitHubPrivateRepo, "tool", "1.0",
		"https://github.com/o/r/archive/v1.tar.gz", privateSum())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != privateBody {
		t.Errorf("%s: %q, %v", path, got, err)
	}
}

func TestFetchPrivateSourceFailsAsBrewDoes(t *testing.T) {
	fakeGitHub(t)
	release := "https://github.com/o/r/releases/download/v1/tool.tar.gz"
	for name, c := range map[string]struct {
		token, strategy, url, want string
	}{
		"no token":         {"", GitHubPrivateRelease, release, "Environmental variable HOMEBREW_GITHUB_API_TOKEN is required."},
		"no repo access":   {"secret", GitHubPrivateRelease, "https://github.com/o/gone/releases/download/v1/tool.tar.gz", "HOMEBREW_GITHUB_API_TOKEN can not access the repository: o/gone"},
		"no such asset":    {"secret", GitHubPrivateRelease, "https://github.com/o/r/releases/download/v1/missing.tar.gz", "Asset file not found."},
		"not a release":    {"secret", GitHubPrivateRelease, "https://github.com/o/r/archive/v1.tar.gz", "Invalid url pattern for GitHub Release."},
		"not a repository": {"secret", GitHubPrivateRepo, "https://example.com/o/r/x.tar.gz", "Invalid url pattern for GitHub Repository."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOMEBREW_GITHUB_API_TOKEN", c.token)
			_, err := fetcher(t).FetchPrivateSource(context.Background(), c.strategy, "tool", "1.0", c.url, privateSum())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("err leaks the token: %v", err)
			}
		})
	}
}
