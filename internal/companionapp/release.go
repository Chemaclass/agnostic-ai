package companionapp

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Repository and distribution coordinates.
const (
	RepoOwner       = "Chemaclass"
	RepoName        = "agnostic-ai"
	BinaryName      = "agnostic-ai"
	ReleasesHTMLURL = "https://github.com/" + RepoOwner + "/" + RepoName + "/releases"
	ReleasesBaseURL = ReleasesHTMLURL + "/download"
	// LatestReleaseURL is the HTML redirect and does not use the GitHub API quota.
	LatestReleaseURL = ReleasesHTMLURL + "/latest"
	userAgent        = RepoName + "-upgrade"
)

// releaseVersionRE matches the release tags this repo publishes. The
// value is interpolated into a release asset URL, so anything else is
// refused here rather than downloaded as a 404 the user has to decode.
var releaseVersionRE = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

func ValidReleaseVersion(version string) bool {
	return releaseVersionRE.MatchString(version)
}

// Resolution failures the user can act on, kept as sentinels so callers
// and tests can tell "GitHub throttled us" from "there is no release".
var (
	ErrReleaseRateLimited = errors.New("github is rate limiting this network; wait a minute and retry, or pin a version")
	ErrNoPublishedRelease = errors.New("no published release found")
)

// FetchLatestRelease resolves the tag of the latest published release.
// Best-effort: a network failure returns an error and the caller proceeds
// without a "Latest" hint.
func FetchLatestRelease(timeout time.Duration) (string, error) {
	return fetchLatestReleaseFrom(LatestReleaseURL, timeout)
}

// fetchLatestReleaseFrom is the testable form of FetchLatestRelease. It
// accepts an explicit URL so tests can point at an httptest.Server.
//
// The tag is the Location header of a single 302, so the redirect is
// deliberately not followed: the page behind it is a few hundred kilobytes
// of HTML, and the default client would fetch all of it to tell us
// something we already have. A User-Agent is set because GitHub answers
// unidentified clients with 403 under load.
func fetchLatestReleaseFrom(url string, timeout time.Duration) (string, error) {
	client := &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusTooManyRequests:
		return "", fmt.Errorf("%s: %w", url, ErrReleaseRateLimited)
	case resp.StatusCode == http.StatusNotFound:
		return "", fmt.Errorf("%s: %w", url, ErrNoPublishedRelease)
	case resp.StatusCode < 300 || resp.StatusCode > 399:
		return "", fmt.Errorf("%s: unexpected response %s", url, resp.Status)
	}

	tag := tagFromReleaseLocation(resp.Header.Get("Location"))
	if tag == "" {
		return "", fmt.Errorf("%s: %w", url, ErrNoPublishedRelease)
	}
	return tag, nil
}

// tagFromReleaseLocation pulls the tag out of a /releases/tag/<tag>
// redirect target, in the prefix-less form version comparisons use. It
// returns "" for any location that is not a tag page, which is what a
// repository with no releases redirects to.
func tagFromReleaseLocation(location string) string {
	const marker = "/releases/tag/"
	i := strings.LastIndex(location, marker)
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(location[i+len(marker):]), "v")
}
