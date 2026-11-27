package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	downloadNameTimeout     = 15 * time.Second
	maxRedirects            = 10
	contentDispositionParam = "response-content-disposition"
	incompleteSuffix        = ".incomplete"
)

var attachmentFilename = regexp.MustCompile(`(?i)attachment;\s*filename=(.+)`)

// downloadPath is AbstractFileDownloadStrategy#cached_location: a single file already cached for the URL
// wins, otherwise the URL's hash and the name brew would download it as.
func downloadPath(cache, downloadURL string, name func() string) string {
	sum := sha256.Sum256([]byte(downloadURL))
	stem := hex.EncodeToString(sum[:]) + "--"
	cached, _ := filepath.Glob(filepath.Join(cache, downloadsDir, stem+"*"))
	cached = slices.DeleteFunc(cached, func(p string) bool { return strings.HasSuffix(p, incompleteSuffix) })
	if len(cached) == 1 {
		return cached[0]
	}
	return filepath.Join(cache, downloadsDir, stem+name())
}

// resolveDownloadName is CurlDownloadStrategy#resolve_url_basename_time_file_size's basename: the last
// Content-Disposition filename along the redirects, else the final URL's name. It falls back to the
// URL's own name when the server cannot be reached, as brew does.
func resolveDownloadName(ctx context.Context, hc *http.Client, rawURL string) string {
	ctx, cancel := context.WithTimeout(ctx, downloadNameTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return parseBasename(rawURL, true)
	}
	var disposition string
	remember := func(h http.Header) {
		if name := dispositionName(h.Get("Content-Disposition")); name != "" {
			disposition = name
		}
	}
	client := *hc
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return http.ErrUseLastResponse
		}
		if next.Response != nil {
			remember(next.Response.Header)
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return parseBasename(rawURL, true)
	}
	defer func() { _ = resp.Body.Close() }()
	remember(resp.Header)
	if disposition != "" {
		return disposition
	}
	finalURL := resp.Request.URL.String()
	return parseBasename(finalURL, finalURL == rawURL)
}

func dispositionName(header string) string {
	if header == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(header)
	if err != nil || params["filename"] == "" {
		return ""
	}
	return path.Base(params["filename"])
}

// parseBasename is AbstractFileDownloadStrategy#parse_basename.
func parseBasename(rawURL string, searchQuery bool) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" {
		return path.Base(rawURL)
	}
	var pathParts, queryParts []string
	for kv := range strings.SplitSeq(u.RawQuery, "&") {
		key, value, _ := strings.Cut(kv, "=")
		key, _ = url.QueryUnescape(key)
		value, _ = url.QueryUnescape(value)
		if searchQuery {
			queryParts = append(queryParts, value)
		}
		if name, ok := dispositionFilename(value); ok && key == contentDispositionParam {
			return path.Base(name)
		}
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part, _ = url.PathUnescape(part); part != "" {
			pathParts = append(pathParts, part)
		}
	}
	if u.Scheme != "file" {
		for _, part := range slices.Backward(slices.Concat(pathParts, queryParts)) {
			if base := path.Base(part); hasExtension(base) {
				return base
			}
		}
	}
	if len(pathParts) == 0 {
		return ""
	}
	return path.Base(pathParts[len(pathParts)-1])
}

// dispositionFilename unquotes the filename the way brew's `(["']?)(.+)\1` does.
func dispositionFilename(value string) (string, bool) {
	m := attachmentFilename.FindStringSubmatch(value)
	if m == nil {
		return "", false
	}
	name := m[1]
	if name[0] == '"' || name[0] == '\'' {
		if last := strings.LastIndexByte(name, name[0]); last > 0 {
			return name[1:last], true
		}
	}
	return name, true
}

var (
	bottleExtension  = regexp.MustCompile(`\.[a-z0-9_]+\.bottle\.(?:\d+\.)?tar\.gz$`)
	archiveExtension = regexp.MustCompile(`\.(?:tar|cpio|pax)\.(?:gz|bz2|lz|xz|zst|Z)$`)
	versionLike      = regexp.MustCompile(`\b\d+\.\d+[^.]*$`)
)

// hasExtension is a non-empty Pathname#extname as brew extends it: version numbers are not extensions.
func hasExtension(name string) bool {
	switch {
	case bottleExtension.MatchString(name), archiveExtension.MatchString(name):
		return true
	case versionLike.MatchString(name) && !strings.HasSuffix(name, ".7z"):
		return false
	}
	return strings.LastIndex(name, ".") > 0
}

func (e *env) downloadClient() *http.Client {
	if e.client != nil && e.client.HTTP != nil {
		return e.client.HTTP
	}
	return http.DefaultClient
}
