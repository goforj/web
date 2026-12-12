package webindex

import (
	"os"
	"testing"
)

// TestCandidateSyncFailure checks that async writeback failures prevent publication.
func TestCandidateSyncFailure(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	var group candidateSyncGroup
	if err := group.sync(writer); err != nil {
		t.Fatal(err)
	}
	var aborted candidateSyncGroup
	if err := aborted.sync(writer); err != nil {
		t.Fatal(err)
	}
	if err := aborted.close(); err == nil {
		t.Error("cleanup lost the pending writeback failure")
	}
	if err := group.flush(); err == nil {
		t.Error("flush accepted a pipe that cannot be synced")
	}
	if err := group.close(); err != nil {
		t.Fatal(err)
	}
}

// TestCandidateSyncEarlyClose exercises cleanup after another worker aborts preparation.
func TestCandidateSyncEarlyClose(t *testing.T) {
	var group candidateSyncGroup
	dir := t.TempDir()
	for range 8 {
		f, err := os.CreateTemp(dir, "pending")
		if err != nil {
			t.Fatal(err)
		}
		if err := group.sync(f); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := group.close(); err != nil {
		t.Fatal(err)
	}
	for _, file := range group.files {
		if _, err := file.Stat(); err == nil {
			t.Error("cleanup retained an open candidate")
		}
	}
}
