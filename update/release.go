package update

import (
	"context"
	"encoding/json"
	"fmt"
	"go/version"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const goReleasesURL = "https://go.dev/dl/?mode=json&include=all"

// ReleaseSource provides the list of released stable Go versions.
type ReleaseSource interface {
	Stable(ctx context.Context) ([]string, error)
}

// HTTPReleaseSource fetches Go releases from go.dev.
type HTTPReleaseSource struct {
	client *http.Client
	url    string
}

func NewHTTPReleaseSource() *HTTPReleaseSource {
	return &HTTPReleaseSource{
		client: &http.Client{Timeout: 10 * time.Second},
		url:    goReleasesURL,
	}
}

func (s *HTTPReleaseSource) Stable(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch Go releases: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch Go releases: unexpected status %s", resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read Go releases: %w", err)
	}

	var raw []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse Go releases: %w", err)
	}

	stable := make([]string, 0, len(raw))
	for _, release := range raw {
		if release.Stable {
			stable = append(stable, normalizeGoVersion(release.Version))
		}
	}

	sortVersionsDesc(stable)

	return stable, nil
}

type releaseCache struct {
	FetchedAt time.Time `json:"fetchedAt"`
	Versions  []string  `json:"versions"`
}

// CachedReleaseSource caches releases on disk and falls back to stale data.
type CachedReleaseSource struct {
	path    string
	ttl     time.Duration
	source  ReleaseSource
	refresh bool
	now     func() time.Time
}

func NewCachedReleaseSource(path string, ttl time.Duration, source ReleaseSource) *CachedReleaseSource {
	return &CachedReleaseSource{path: path, ttl: ttl, source: source, now: time.Now}
}

func (s *CachedReleaseSource) SetRefresh(refresh bool) {
	s.refresh = refresh
}

func (s *CachedReleaseSource) SetTTL(ttl time.Duration) {
	if ttl > 0 {
		s.ttl = ttl
	}
}

func (s *CachedReleaseSource) Stable(ctx context.Context) ([]string, error) {
	if !s.refresh {
		if cached, ok := s.readCache(); ok && s.now().Sub(cached.FetchedAt) < s.ttl {
			return cached.Versions, nil
		}
	}

	versions, err := s.source.Stable(ctx)
	if err != nil {
		if cached, ok := s.readCache(); ok && len(cached.Versions) > 0 {
			return cached.Versions, nil
		}
		return nil, err
	}

	s.writeCache(versions)
	return versions, nil
}

func (s *CachedReleaseSource) readCache() (releaseCache, bool) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return releaseCache{}, false
	}

	var cached releaseCache
	if err := json.Unmarshal(data, &cached); err != nil || len(cached.Versions) == 0 {
		return releaseCache{}, false
	}

	return cached, true
}

func (s *CachedReleaseSource) writeCache(versions []string) {
	data, err := json.Marshal(releaseCache{FetchedAt: s.now(), Versions: versions})
	if err != nil {
		return
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}

	_ = os.WriteFile(s.path, data, 0o644)
}

// OfflineReleaseSource only reads previously cached releases.
type OfflineReleaseSource struct {
	path string
}

func NewOfflineReleaseSource(path string) *OfflineReleaseSource {
	return &OfflineReleaseSource{path: path}
}

func (s *OfflineReleaseSource) Stable(context.Context) ([]string, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("offline: no cached Go releases at %s: %w", s.path, err)
	}

	var cached releaseCache
	if err := json.Unmarshal(data, &cached); err != nil {
		return nil, fmt.Errorf("offline: invalid Go releases cache: %w", err)
	}
	if len(cached.Versions) == 0 {
		return nil, fmt.Errorf("offline: cached Go releases are empty")
	}

	return cached.Versions, nil
}

func releaseCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "whiterose", "go-releases.json"), nil
}

func defaultReleaseSource() ReleaseSource {
	path, err := releaseCachePath()
	if err != nil {
		return NewHTTPReleaseSource()
	}
	return NewCachedReleaseSource(path, 24*time.Hour, NewHTTPReleaseSource())
}

func normalizeGoVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "go")
}

func sortVersionsDesc(list []string) {
	sort.Slice(list, func(i, j int) bool {
		return version.Compare(withGoPrefix(list[i]), withGoPrefix(list[j])) > 0
	})
}

func hasVersion(list []string, target string) bool {
	want := normalizeGoVersion(target)
	for _, v := range list {
		if normalizeGoVersion(v) == want {
			return true
		}
	}
	return false
}

func latestStable(list []string) string {
	best := ""
	for _, v := range list {
		if best == "" || version.Compare(withGoPrefix(v), withGoPrefix(best)) > 0 {
			best = normalizeGoVersion(v)
		}
	}
	return best
}

func latestPatchOf(list []string, current string) string {
	parts := strings.Split(normalizeGoVersion(current), ".")
	if len(parts) < 2 {
		return ""
	}

	prefix := parts[0] + "." + parts[1]
	best := ""
	for _, v := range list {
		normalized := normalizeGoVersion(v)
		vparts := strings.Split(normalized, ".")
		if len(vparts) < 2 || vparts[0]+"."+vparts[1] != prefix {
			continue
		}
		if best == "" || version.Compare(withGoPrefix(normalized), withGoPrefix(best)) > 0 {
			best = normalized
		}
	}

	return best
}
