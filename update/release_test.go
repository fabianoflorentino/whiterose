package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestHTTPReleaseSource(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"version":"go1.27.4","stable":true},
			{"version":"go1.26.11","stable":true},
			{"version":"go1.28.0-rc.1","stable":false}
		]`)
	}))
	defer server.Close()

	source := &HTTPReleaseSource{client: server.Client(), url: server.URL}

	versions, err := source.Stable(context.Background())
	if err != nil {
		t.Fatalf("Stable() error = %v", err)
	}
	if len(versions) != 2 || versions[0] != "1.27.4" || versions[1] != "1.26.11" {
		t.Errorf("unexpected versions: %v", versions)
	}
}

func TestCachedReleaseSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "go-releases.json")
	source := NewCachedReleaseSource(path, time.Hour, &fakeReleaseSource{versions: []string{"1.27.4"}})

	versions, err := source.Stable(context.Background())
	if err != nil {
		t.Fatalf("Stable() error = %v", err)
	}
	if len(versions) != 1 || versions[0] != "1.27.4" {
		t.Errorf("unexpected versions: %v", versions)
	}

	stale := NewCachedReleaseSource(path, 0, &fakeReleaseSource{err: errors.New("network down")})
	versions, err = stale.Stable(context.Background())
	if err != nil {
		t.Fatalf("Stable() stale fallback error = %v", err)
	}
	if len(versions) != 1 || versions[0] != "1.27.4" {
		t.Errorf("unexpected stale versions: %v", versions)
	}
}

func TestOfflineReleaseSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "go-releases.json")

	if _, err := NewOfflineReleaseSource(path).Stable(context.Background()); err == nil {
		t.Error("expected error with no cache")
	}

	cached := NewCachedReleaseSource(path, time.Hour, &fakeReleaseSource{versions: []string{"1.27.4"}})
	if _, err := cached.Stable(context.Background()); err != nil {
		t.Fatalf("failed to prime cache: %v", err)
	}

	versions, err := NewOfflineReleaseSource(path).Stable(context.Background())
	if err != nil {
		t.Fatalf("Stable() error = %v", err)
	}
	if len(versions) != 1 || versions[0] != "1.27.4" {
		t.Errorf("unexpected versions: %v", versions)
	}
}
