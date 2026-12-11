package webindex

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestEditEnvironmentMatchesToolchain checks ordinary, persisted and process-specific Go settings.
func TestEditEnvironmentMatchesToolchain(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "off")
	config := filepath.Join(root, "env")
	t.Setenv("GOENV", config)
	if err := os.WriteFile(config, []byte("GOFLAGS=-tags=local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, env, err := indexCacheGoEnvironment(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	q := captureEditEnvironment(env)
	if q == nil {
		t.Skip("custom Go launcher or compiler configuration requires the complete environment query")
	}
	if got := q.resolve(t.Context(), root); !reflect.DeepEqual(got, env) {
		t.Fatalf("fast environment differs from the complete Go query")
	}
	if err := os.WriteFile(config, []byte("GOFLAGS=-tags=other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if q.resolve(t.Context(), root) != nil {
		t.Fatal("reused compiler defaults after a persisted configuration edit")
	}
	if err := os.WriteFile(config, []byte("CGO_CFLAGS=-g\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := captureEditEnvironment(env); got != nil {
		t.Fatal("accepted a persisted custom compiler flag")
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CGO_CFLAGS", "-g")
	if got := captureEditEnvironment(env); got != nil {
		t.Fatal("accepted a process-specific compiler flag")
	}
}
