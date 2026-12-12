//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package webindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestArtifactFileLockTimeoutReleasesProcessLock checks that an external publisher cannot strand the local registry.
func TestArtifactFileLockTimeoutReleasesProcessLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	file, err := os.Create(filepath.Join(dir, artifactLockFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	held, err := acquireArtifactFileLock(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := AcquireArtifactPublicationLock(wait, path); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for an external publisher returned %v", err)
	}
	if err := unlockArtifactFile(file, held); err != nil {
		t.Fatal(err)
	}
	retry, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	lock, err := AcquireArtifactPublicationLock(retry, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}
