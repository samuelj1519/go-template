package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCheckMode(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
		ok   bool
	}{
		{nil, "check", true},
		{[]string{"fmt"}, "fmt", true},
		{[]string{"pre-commit"}, "pre-commit", true},
		{[]string{"vuln"}, "vuln", true},
		{[]string{"unknown"}, "", false},
		{[]string{"vuln", "extra"}, "", false},
	} {
		got, err := checkMode(tc.args)
		if (err == nil) != tc.ok || got != tc.want {
			t.Fatalf("checkMode(%v) = %q, %v; want %q, ok=%v", tc.args, got, err, tc.want, tc.ok)
		}
	}
}

func TestResolveTool(t *testing.T) {
	t.Run("env override", func(t *testing.T) {
		t.Setenv("TEST_TOOL_BIN", "/custom/bin/tool")
		name, args := resolveTool("TEST_TOOL_BIN", "example.com/tool@v1.0.0", "run")
		if name != "/custom/bin/tool" || !slices.Equal(args, []string{"run"}) {
			t.Fatalf("resolveTool() = %q, %v; want /custom/bin/tool, [run]", name, args)
		}
	})

	t.Run("default pinned go run", func(t *testing.T) {
		t.Setenv("TEST_TOOL_BIN", "")
		name, args := resolveTool("TEST_TOOL_BIN", "example.com/tool@v1.0.0", "run")
		wantArgs := []string{"run", "example.com/tool@v1.0.0", "run"}
		if name != "go" || !slices.Equal(args, wantArgs) {
			t.Fatalf("resolveTool() = %q, %v; want go, %v", name, args, wantArgs)
		}
	})
}

func TestFormattingIncludesBuildVariants(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"cgo", "package example\n\nimport \"C\"\n\nfunc   Cgo() {}\n"},
		{"ignored", "//go:build freebsd\n\npackage example\n\nfunc   Ignored() {}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			t.Setenv("GOWORK", "off")
			writeCheckFile(t, root, "go.mod", "module example.com/format\n\ngo 1.27.5\n")
			writeCheckFile(t, root, "active.go", "package example\n")
			writeCheckFile(t, root, ".worktrees/wip/ignored_wip.go", "package wip\n\nfunc   Unformatted() {}\n")
			writeCheckFile(t, root, tc.name+".go", tc.source)
			err := checkFormat()
			if err == nil || !strings.Contains(err.Error(), "unformatted Go files") {
				t.Fatalf("checkFormat() error = %v, want unformatted diagnostic", err)
			}
			if strings.Contains(err.Error(), ".worktrees") {
				t.Fatalf("checkFormat() scanned ignored .worktrees directory: %v", err)
			}
			if err := check([]string{"fmt"}); err != nil {
				t.Fatalf("check(fmt) error = %v", err)
			}
			if err := checkFormat(); err != nil {
				t.Fatalf("checkFormat() after fmt error = %v", err)
			}
			wipData, err := os.ReadFile(filepath.Join(root, ".worktrees/wip/ignored_wip.go"))
			if err != nil {
				t.Fatal(err)
			}
			if string(wipData) != "package wip\n\nfunc   Unformatted() {}\n" {
				t.Fatalf("check(fmt) modified ignored .worktrees file: %q", wipData)
			}
		})
	}
}

func TestGoFilesDirectoryFiltering(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GOWORK", "off")

	unformatted := "package sample\n\nfunc   Bad() {}\n"
	writeCheckFile(t, root, "go.mod", "module example.com/filter\n\ngo 1.27.5\n")
	writeCheckFile(t, root, "artifacts/ignored.go", unformatted)
	writeCheckFile(t, root, "vendor/ignored.go", unformatted)
	writeCheckFile(t, root, "internal/.hidden/ignored.go", unformatted)
	writeCheckFile(t, root, "internal/artifacts/keep.go", unformatted)
	writeCheckFile(t, root, "internal/vendor/keep.go", unformatted)

	paths, err := goFiles()
	if err != nil {
		t.Fatalf("goFiles() error = %v", err)
	}
	want := []string{
		filepath.Join("internal", "artifacts", "keep.go"),
		filepath.Join("internal", "vendor", "keep.go"),
	}
	if !slices.Equal(paths, want) {
		t.Fatalf("goFiles() = %v; want %v", paths, want)
	}

	if err := check([]string{"fmt"}); err != nil {
		t.Fatalf("check(fmt) error = %v", err)
	}
	if err := checkFormat(); err != nil {
		t.Fatalf("checkFormat() after fmt error = %v", err)
	}
	for _, ignored := range []string{"artifacts/ignored.go", "vendor/ignored.go", "internal/.hidden/ignored.go"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ignored)))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != unformatted {
			t.Fatalf("check(fmt) modified ignored file %s: %q", ignored, data)
		}
	}
}

func TestFormattingSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	externalFile := filepath.Join(outside, "external.go")
	unformatted := "package external\n\nfunc   External() {}\n"
	if err := os.WriteFile(externalFile, []byte(unformatted), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Chdir(root)
	t.Setenv("GOWORK", "off")
	writeCheckFile(t, root, "go.mod", "module example.com/symlink\n\ngo 1.27.5\n")
	writeCheckFile(t, root, "main.go", "package main\n")

	if err := os.Symlink(externalFile, filepath.Join(root, "linked.go")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("Windows runner lacks symlink privilege")
		}
		t.Fatal(err)
	}

	if err := checkFormat(); err != nil {
		t.Fatalf("checkFormat() scanned symlinked file: %v", err)
	}
	if err := check([]string{"fmt"}); err != nil {
		t.Fatalf("check(fmt) error = %v", err)
	}
	got, err := os.ReadFile(externalFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != unformatted {
		t.Fatalf("check(fmt) modified external symlink target: %q", got)
	}
}

func writeCheckFile(t *testing.T, root, name, data string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
