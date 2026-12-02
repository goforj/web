package web_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestReadmeQuickStart exercises the HTTP handler from the exact README program.
func TestReadmeQuickStart(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(readme), "## Quick start\n")
	_, program, opened := strings.Cut(section, "```go\n")
	program, _, closed := strings.Cut(program, "\n```")
	if !ok || !opened || !closed {
		t.Fatal("missing README quick start program")
	}

	dir := t.TempDir()
	mainFile := filepath.Join(dir, "main.go")
	testFile := filepath.Join(dir, "routes_test.go")
	if err := os.WriteFile(mainFile, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testFile, []byte(routeTest), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "go", "test", mainFile, testFile).CombinedOutput(); err != nil {
		t.Fatalf("README routes: %v\n%s", err, output)
	}
}

const routeTest = `package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRoutes verifies the same endpoint responses shown in the README.
func TestRoutes(t *testing.T) {
	handler := routes()
	for path, want := range map[string]string{
		"/healthz": "ok",
		"/users/42": "{\"id\":\"42\",\"name\":\"user-42\"}",
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != want {
			t.Errorf("%s: got %d %q, want 200 %q", path, response.Code, response.Body.String(), want)
		}
	}
}
`
