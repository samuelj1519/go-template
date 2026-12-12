package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

var (
	gonewOnce    sync.Once
	gonewPath    string
	gonewTempDir string
	gonewErr     error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if gonewTempDir != "" {
		_ = os.RemoveAll(gonewTempDir)
	}
	os.Exit(code)
}

func TestMaintenanceFormatting(t *testing.T) {
	inputs, err := files(".")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range inputs {
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		formatted, err := format.Source(data)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, formatted) {
			t.Fatalf("%s needs gofmt; run gofmt -w from tools/template-tests", name)
		}
	}
}

func repository(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func cleanGitEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	env, err := isolatedGitEnv(os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	return append(env, extra...)
}

func initRepository(t *testing.T, root string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if _, err := command(t, root, cleanGitEnv(t), "git", "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
}

func TestPackReproducible(t *testing.T) {
	root := repository(t)
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		if err := pack(filepath.Join(root, "template"), dir); err != nil {
			t.Fatal(err)
		}
	}
	aFiles, err := files(a)
	if err != nil {
		t.Fatal(err)
	}
	bFiles, err := files(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(aFiles) != len(bFiles) {
		t.Fatal("proxy file count differs")
	}
	for name, data := range aFiles {
		if !bytes.Equal(data, bFiles[name]) {
			t.Fatalf("nondeterministic proxy %s", name)
		}
	}
}

func TestPackExcludesNonSourceInputs(t *testing.T) {
	gitignore, err := os.ReadFile(filepath.Join(repository(t), "template", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	inputs := map[string]string{
		".gitignore":                  string(gitignore),
		"go.mod":                      "module " + module + "\n",
		"nested/artifacts/keep.txt":   "ordinary nested source fixture",
		"app":                         "synthetic built binary",
		"app.exe":                     "synthetic built windows binary",
		"check":                       "synthetic built check binary",
		"check.exe":                   "synthetic built windows check binary",
		".env":                        "FAKE_TOKEN=synthetic",
		".env.local":                  "FAKE_TOKEN=synthetic",
		"nested/.env":                 "FAKE_TOKEN=synthetic",
		"artifacts/coverage.out":      "synthetic runtime output",
		"bin/app":                     "synthetic binary",
		".worktrees/review/go.mod":    "synthetic worktree",
		"cpu.test":                    "synthetic test binary",
		"nested/cpu.test":             "synthetic test binary",
		"cpu.test.exe":                "synthetic windows test binary",
		"nested/cpu.test.exe":         "synthetic windows test binary",
		".handoff":                    "synthetic maintainer state",
		".claude/settings.local.json": "synthetic ignored agent settings",
		".cursor/settings.json":       "synthetic ignored agent settings",
		".idea/workspace.xml":         "synthetic locally excluded settings",
	}
	writeFiles(t, root, inputs)
	initRepository(t, root)
	writeFiles(t, root, map[string]string{".git/info/exclude": ".idea/\n"})
	proxy := filepath.Join(t.TempDir(), "proxy")
	if err := pack(root, proxy); err != nil {
		t.Fatal(err)
	}
	got := packedFiles(t, proxy)
	sources := map[string]bool{".gitignore": true, "go.mod": true, "nested/artifacts/keep.txt": true}
	for name := range inputs {
		if !sources[name] && got[name] {
			t.Errorf("packed non-source input %s", name)
		}
	}
	if got[".git/config"] {
		t.Error("packed repository metadata")
	}
	for name := range sources {
		if !got[name] {
			t.Errorf("omitted source input %s", name)
		}
	}
	if len(got) != len(sources) {
		t.Errorf("archive contains %d files, want %d", len(got), len(sources))
	}
}

func TestPackKeepsSourceDirsMatchingIgnoredBinaries(t *testing.T) {
	gitignore, err := os.ReadFile(filepath.Join(repository(t), "template", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	inputs := map[string]string{
		".gitignore":                         string(gitignore),
		"go.mod":                             "module " + module + "\n",
		"app/service.go":                     "package app\n",
		"app.exe/keep.txt":                   "ordinary directory fixture",
		"check/validator.go":                 "package check\n",
		"check.exe/keep.txt":                 "ordinary directory fixture",
		"internal/example.test/keep.go":      "package example\n",
		"internal/example.test.exe/keep.txt": "ordinary directory fixture",
	}
	writeFiles(t, root, inputs)
	initRepository(t, root)
	proxy := filepath.Join(t.TempDir(), "proxy")
	if err := pack(root, proxy); err != nil {
		t.Fatal(err)
	}
	got := packedFiles(t, proxy)
	for name := range inputs {
		if !got[name] {
			t.Errorf("omitted source directory file %s", name)
		}
	}
	if len(got) != len(inputs) {
		t.Errorf("archive contains %d files, want %d", len(got), len(inputs))
	}
}

func writeFiles(t *testing.T, root string, inputs map[string]string) {
	t.Helper()
	for name, data := range inputs {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func packedFiles(t *testing.T, proxy string) map[string]bool {
	t.Helper()
	outputs, err := files(proxy)
	if err != nil {
		t.Fatal(err)
	}
	var archiveData []byte
	for name, data := range outputs {
		if strings.HasSuffix(name, ".zip") {
			archiveData = data
		}
	}
	archive, err := zip.NewReader(bytes.NewReader(archiveData), int64(len(archiveData)))
	if err != nil {
		t.Fatal(err)
	}
	result := make(map[string]bool)
	for _, entry := range archive.File {
		remainder := strings.TrimPrefix(entry.Name, module+"@")
		_, name, ok := strings.Cut(remainder, "/")
		if !ok {
			t.Fatalf("invalid archive entry %q", entry.Name)
		}
		result[name] = true
	}
	return result
}

func TestTemplateLinksRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(root, "link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("Windows runner lacks symlink privilege")
		}
		t.Fatal(err)
	}
	if _, err := files(root); err == nil {
		t.Fatal("accepted dangling template link")
	}
}

func TestPackRejectsUntrackedSymlink(t *testing.T) {
	root := t.TempDir()
	initRepository(t, root)
	writeFiles(t, root, map[string]string{
		"go.mod": "module " + module + "\n",
	})
	if err := pack(root, filepath.Join(t.TempDir(), "proxy")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("go.mod", filepath.Join(root, "synthetic-link")); err != nil {
		t.Skip("cannot create symlink: " + err.Error())
	}
	names, err := gitFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, name := range names {
		if name == "synthetic-link" {
			listed = true
		}
	}
	if !listed {
		t.Fatalf("untracked symlink absent from Git listing: %q", names)
	}
	if err := pack(root, filepath.Join(t.TempDir(), "proxy")); err == nil {
		t.Fatal("accepted untracked symlink")
	}
}

func TestPackArchiveCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name  string
		extra map[string]string
		valid bool
	}{
		{"vendor modules.txt", map[string]string{"vendor/modules.txt": "# vendored\n"}, false},
		{"vendor package", map[string]string{"vendor/example.com/dep/dep.go": "package dep\n"}, false},
		{"nested vendor package", map[string]string{"internal/vendor/example.com/dep/dep.go": "package dep\n"}, false},
		{"nested module", map[string]string{"sub/go.mod": "module example.com/sub\n"}, false},
		{"nested module uppercase", map[string]string{"sub/GO.MOD": "module example.com/sub\n"}, false},
		{"hg archival", map[string]string{".hg_archival.txt": "node: synthetic\n"}, false},
		{"ordinary vendor package name", map[string]string{"internal/vendor/keep.go": "package vendor\n"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			initRepository(t, root)
			writeFiles(t, root, map[string]string{"go.mod": "module " + module + "\n"})
			writeFiles(t, root, tc.extra)
			err := pack(root, filepath.Join(t.TempDir(), "proxy"))
			if tc.valid && err != nil {
				t.Fatalf("pack() unexpected error = %v", err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("pack() accepted incompatible archive input %v", tc.extra)
			}
		})
	}
}

func TestValidateArchiveInputsPathRules(t *testing.T) {
	for _, tc := range []struct {
		name  string
		path  string
		valid bool
	}{
		{"ordinary file", "docs/architecture.md", true},
		{"colon char", "report:2026.txt", false},
		{"question mark", "query?.txt", false},
		{"windows reserved", "docs/CON.txt", false},
		{"trailing dot", "docs/file.", false},
		{"hg archival", ".hg_archival.txt", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateArchiveInputs([]string{"go.mod", tc.path})
			if tc.valid && err != nil {
				t.Fatalf("validateArchiveInputs(%q) unexpected error = %v", tc.path, err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("validateArchiveInputs(%q) accepted invalid archive path", tc.path)
			}
		})
	}
}

func TestGitFilesIgnoresStderr(t *testing.T) {
	root := t.TempDir()
	initRepository(t, root)
	writeFiles(t, root, map[string]string{"go.mod": "module " + module + "\n"})
	t.Setenv("GIT_TRACE", "1")
	if err := pack(root, filepath.Join(t.TempDir(), "proxy")); err != nil {
		t.Fatalf("pack() failed with GIT_TRACE=1: %v", err)
	}
}

func command(t *testing.T, dir string, env []string, name string, args ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	data, err := cmd.CombinedOutput()
	t.Logf("cwd=%s command=%s %v\n%s", dir, name, args, data)
	return data, err
}

func goCommand(t *testing.T, dir, base, cache string, args ...string) ([]byte, error) {
	t.Helper()
	env := cleanGitEnv(t, "GOWORK=off")
	if cache != "" {
		env = append(env, "GOCACHE="+filepath.Join(base, cache))
	}
	return command(t, dir, env, "go", args...)
}

func gonewBinary(t *testing.T) string {
	t.Helper()
	if tool := strings.TrimSpace(os.Getenv("GONEW_BIN")); tool != "" {
		if filepath.Base(tool) != tool {
			abs, err := filepath.Abs(tool)
			if err != nil {
				t.Fatal(err)
			}
			return abs
		}
		return tool
	}
	gonewOnce.Do(func() {
		gonewTempDir, gonewErr = os.MkdirTemp("", "template-tests-gonew-*")
		if gonewErr != nil {
			return
		}
		cmd := exec.Command("go", "install", gonew)
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOBIN="+gonewTempDir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			gonewErr = fmt.Errorf("install %s: %w\n%s", gonew, err, out)
			return
		}
		bin := filepath.Join(gonewTempDir, "gonew")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		gonewPath = bin
	})
	if gonewErr != nil {
		t.Fatal(gonewErr)
	}
	return gonewPath
}

func generate(t *testing.T, base, proxy, name, destination string) error {
	t.Helper()
	tool := gonewBinary(t)
	args := []string{module + "@" + version, name, destination}
	env := append(os.Environ(),
		"GOPROXY="+proxy+",off",
		"GONOPROXY=none",
		"GONOSUMDB="+module,
		"GOWORK=off",
		"GOMODCACHE="+filepath.Join(base, "mod"),
		"GOFLAGS=-modcacherw",
	)
	_, err := command(t, base, env, tool, args...)
	return err
}

func TestNativeGeneration(t *testing.T) {
	root := repository(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proxy := filepath.Join(base, "proxy with spaces")
	if err := pack(filepath.Join(root, "template"), proxy); err != nil {
		t.Fatal(err)
	}
	proxyPath := proxyURL(proxy)
	name := "example.com/acme/my-project/v2"
	a, b := filepath.Join(base, "project-a"), filepath.Join(base, "project-b")
	for _, dst := range []string{a, b} {
		if err := generate(t, base, proxyPath, name, dst); err != nil {
			t.Fatal(err)
		}
	}
	assertExpectedManifest(t, a)
	assertGeneratedFiles(t, root, name, a, b)
	assertPrivateFilesAbsent(t, a)
	checkGeneratedProjects(t, base, a, b)
	assertDestinationSafety(t, base, proxyPath, name, a)
	assertSourceIdentity(t, base, name, a)
	assertImports(t, base, name, a)
}

func TestGenerateIsolatesFromGoPrivate(t *testing.T) {
	root := repository(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proxy := filepath.Join(base, "proxy")
	if err := pack(filepath.Join(root, "template"), proxy); err != nil {
		t.Fatal(err)
	}
	// Ensure gonew is prepared before locking down GOPRIVATE and GOVCS.
	_ = gonewBinary(t)
	t.Setenv("GOPRIVATE", "github.com/samuelj1519/*")
	t.Setenv("GONOPROXY", "")
	t.Setenv("GOVCS", "*:off")

	dst := filepath.Join(base, "isolated")
	if err := generate(t, base, proxyURL(proxy), "example.com/acme/isolated", dst); err != nil {
		t.Fatalf("generate() failed under matching GOPRIVATE: %v", err)
	}
	assertExpectedManifest(t, dst)
}

func TestModuleNames(t *testing.T) {
	root := repository(t)
	for _, name := range []string{"github.com/acme/orders", "github.com/acme/my-project", "example.com/team/orders/v2"} {
		t.Run(strings.TrimPrefix(name, "github.com/"), func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			proxy := filepath.Join(base, "proxy")
			if err := pack(filepath.Join(root, "template"), proxy); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(base, "destination")
			if err := generate(t, base, proxyURL(proxy), name, project); err != nil {
				t.Fatal(err)
			}
			assertSourceIdentity(t, base, name, project)
			assertImports(t, base, name, project)
			if _, err := goCommand(t, project, base, "build", "test", "./..."); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func assertImports(t *testing.T, base, name, project string) {
	t.Helper()
	data, err := goCommand(t, project, base, "build", "list", "-f", "{{.Name}} {{.ImportPath}} {{join .Imports \" \"}}", "./cmd/app", "./internal/text")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(module+"/")) {
		t.Fatalf("stale template import: %s", data)
	}
	for _, want := range []string{"main " + name + "/cmd/app", "text " + name + "/internal/text"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Fatalf("package identity missing %q: %s", want, data)
		}
	}
}

func TestGeneratedFilesPreserveNonImportModuleText(t *testing.T) {
	root := t.TempDir()
	name := "example.com/orders"
	source := "package example\n\n// " + module + " stays in a comment.\nimport _ \"" + module + "/internal/text\"\n\nvar note = \"" + module + "\"\n"
	generated := "package example\n\n// " + module + " stays in a comment.\nimport _ \"" + name + "/internal/text\"\n\nvar note = \"" + module + "\"\n"
	writeFiles(t, root, map[string]string{
		"template/go.mod":     "module " + module + "\n",
		"template/example.go": source,
		"a/go.mod":            "module " + name + "\n",
		"a/example.go":        generated,
		"b/go.mod":            "module " + name + "\n",
		"b/example.go":        generated,
	})
	initRepository(t, root)
	assertGeneratedFiles(t, root, name, filepath.Join(root, "a"), filepath.Join(root, "b"))
}

func assertExpectedManifest(t *testing.T, project string) {
	t.Helper()
	want := []string{
		".editorconfig",
		".gitattributes",
		".githooks/pre-commit",
		".github/workflows/check.yml",
		".gitignore",
		".golangci.yml",
		"AGENTS.md",
		"LICENSE",
		"README.md",
		"cmd/app/main.go",
		"cmd/app/main_test.go",
		"docs/architecture.md",
		"docs/conventions.md",
		"go.mod",
		"internal/text/normalize.go",
		"internal/text/normalize_test.go",
		"tools/check/main.go",
		"tools/check/main_test.go",
	}
	gotMap := readFiles(t, project)
	got := make([]string, 0, len(gotMap))
	for name := range gotMap {
		got = append(got, name)
	}
	sort.Strings(got)
	if !slices.Equal(got, want) {
		t.Fatalf("generated manifest mismatch:\n got: %v\nwant: %v", got, want)
	}
}

func assertGeneratedFiles(t *testing.T, root, name, a, b string) {
	t.Helper()
	aFiles := readFiles(t, a)
	bFiles := readFiles(t, b)
	inputs, err := templateFiles(filepath.Join(root, "template"))
	if err != nil {
		t.Fatal(err)
	}
	if len(aFiles) != len(inputs) || len(bFiles) != len(inputs) {
		t.Fatalf("export file counts differ: input %d, a %d, b %d", len(inputs), len(aFiles), len(bFiles))
	}
	for path, want := range inputs {
		if strings.HasSuffix(path, ".go") || path == "go.mod" {
			want, err = rewriteModule(path, want, module, name)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(aFiles[path], want) || !bytes.Equal(aFiles[path], bFiles[path]) {
			t.Fatalf("generated file differs: %s", path)
		}
	}
}

func readFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	result, err := files(root)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertPrivateFilesAbsent(t *testing.T, project string) {
	t.Helper()
	for _, name := range []string{"CONTRIBUTING.md", "tools/template-tests/main.go", ".github/workflows/template.yml", ".git/config", ".handoff", "artifacts"} {
		if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Fatalf("exported maintainer/runtime path: %s (%v)", name, err)
		}
	}
}

func checkGeneratedProjects(t *testing.T, base, a, b string) {
	t.Helper()
	if _, err := goCommand(t, a, base, "", "run", "./tools/check"); err != nil {
		t.Fatal(err)
	}
	if _, err := goCommand(t, b, base, "build-b", "test", "./..."); err != nil {
		t.Fatal(err)
	}
}

func assertDestinationSafety(t *testing.T, base, proxyPath, name, project string) {
	t.Helper()
	before, err := os.ReadFile(filepath.Join(project, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := generate(t, base, proxyPath, name, project); err == nil {
		t.Fatal("overwrote occupied destination")
	}
	after, err := os.ReadFile(filepath.Join(project, "go.mod"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("occupied project changed")
	}
	if err := generate(t, base, proxyPath, "invalid path", filepath.Join(base, "invalid")); err == nil {
		t.Fatal("accepted invalid module")
	}
}

func assertSourceIdentity(t *testing.T, base, name, project string) {
	t.Helper()
	metadata, err := goCommand(t, project, base, "build-a", "list", "-m", "-json")
	if err != nil {
		t.Fatal(err)
	}
	var info struct{ Path, Dir string }
	if err := json.Unmarshal(metadata, &info); err != nil {
		t.Fatal(err)
	}
	if info.Path != name || filepath.Clean(info.Dir) != filepath.Clean(project) {
		t.Fatalf("wrong source identity: %+v", info)
	}
}

func TestProxyURL(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/tmp/my proxy", "file:///tmp/my%20proxy"},
		{`C:\Users\runner\my proxy`, "file:///C:/Users/runner/my%20proxy"},
		{"C:/Users/runner/proxy", "file:///C:/Users/runner/proxy"},
	} {
		if got := proxyURL(tc.path); got != tc.want {
			t.Fatalf("proxyURL(%q) = %q; want %q", tc.path, got, tc.want)
		}
	}
}

func TestBehaviorMutations(t *testing.T) {
	root := repository(t)
	for _, tc := range []struct{ name, source string }{
		{
			"accept-empty",
			"package text\n\nimport (\n\t\"errors\"\n\t\"strings\"\n)\n\nvar ErrEmpty = errors.New(\"input must contain a word\")\n\nfunc Normalize(input string) (string, error) {\n\treturn strings.ToLower(strings.Join(strings.Fields(input), \" \")), nil\n}\n",
		},
		{
			"keep-case",
			"package text\n\nimport (\n\t\"errors\"\n\t\"strings\"\n)\n\nvar ErrEmpty = errors.New(\"input must contain a word\")\n\nfunc Normalize(input string) (string, error) {\n\twords := strings.Fields(input)\n\tif len(words) == 0 {\n\t\treturn \"\", ErrEmpty\n\t}\n\treturn strings.Join(words, \" \"), nil\n}\n",
		},
		{
			"wrong-separator",
			"package text\n\nimport (\n\t\"errors\"\n\t\"strings\"\n)\n\nvar ErrEmpty = errors.New(\"input must contain a word\")\n\nfunc Normalize(input string) (string, error) {\n\twords := strings.Fields(input)\n\tif len(words) == 0 {\n\t\treturn \"\", ErrEmpty\n\t}\n\treturn strings.ToLower(strings.Join(words, \"_\")), nil\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			source := filepath.Join(base, "source")
			copyTemplate(t, root, source)
			if err := os.WriteFile(filepath.Join(source, "internal/text/normalize.go"), []byte(tc.source), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := goCommand(t, source, base, "build", "test", "-run=^$", "./internal/..."); err != nil {
				t.Fatalf("mutation does not compile: %v", err)
			}
			out, err := goCommand(t, source, base, "build", "test", "-count=1", "./internal/...")
			if err == nil || !bytes.Contains(out, []byte("--- FAIL: TestNormalize")) {
				t.Fatalf("mutation survived or failed outside assertions: %s (%v)", out, err)
			}
		})
	}
}

func TestLinterGuardrailFalsifiable(t *testing.T) {
	root := repository(t)

	t.Run("rejects production violation and unexplained nolint", func(t *testing.T) {
		base := t.TempDir()
		source := filepath.Join(base, "source")
		copyTemplate(t, root, source)
		probe := `package text

func ProbeForceAssert(v any) string {
	return v.(string)
}

func ProbeNoLint() {
	//nolint
	_ = 1
}
`
		if err := os.WriteFile(filepath.Join(source, "internal/text/probe.go"), []byte(probe), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := goCommand(t, source, base, "", "run", "./tools/check")
		if err == nil {
			t.Fatalf("linter guardrail passed despite violation:\n%s", out)
		}
		if !bytes.Contains(out, []byte("forcetypeassert")) || !bytes.Contains(out, []byte("nolintlint")) {
			t.Fatalf("expected forcetypeassert and nolintlint diagnostics, got:\n%s", out)
		}
	})

	t.Run("does not exempt production files matching _test.go substring", func(t *testing.T) {
		base := t.TempDir()
		source := filepath.Join(base, "source")
		copyTemplate(t, root, source)
		probe := `package text

func ProbeGoldenForceAssert(v any) string {
	return v.(string)
}
`
		if err := os.WriteFile(filepath.Join(source, "internal/text/probe_test.golden.go"), []byte(probe), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := goCommand(t, source, base, "", "run", "./tools/check")
		if err == nil {
			t.Fatalf("linter guardrail passed despite violation in probe_test.golden.go:\n%s", out)
		}
		if !bytes.Contains(out, []byte("forcetypeassert")) {
			t.Fatalf("expected forcetypeassert diagnostic, got:\n%s", out)
		}
	})

	t.Run("allows forcetypeassert in test files", func(t *testing.T) {
		base := t.TempDir()
		source := filepath.Join(base, "source")
		copyTemplate(t, root, source)
		probe := `package text_test

import "testing"

func TestScopedAssertion(t *testing.T) {
	var v any = "ok"
	if v.(string) != "ok" {
		t.Fatal("unexpected")
	}
}
`
		if err := os.WriteFile(filepath.Join(source, "internal/text/scoped_probe_test.go"), []byte(probe), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := goCommand(t, source, base, "", "run", "./tools/check"); err != nil {
			t.Fatalf("scoped test exemption failed: %v\n%s", err, out)
		}
	})
}

func TestPreCommitHookFalsifiable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test runs on POSIX runners")
	}
	root := repository(t)
	base := t.TempDir()
	source := filepath.Join(base, "source")
	copyTemplate(t, root, source)
	initRepository(t, source)

	badFile := filepath.Join(source, "internal/artifacts/bad_fmt.go")
	if err := os.MkdirAll(filepath.Dir(badFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badFile, []byte("package artifacts\n\nfunc   badFmt() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, source, cleanGitEnv(t), "git", "add", "."); err != nil {
		t.Fatal(err)
	}

	env := cleanGitEnv(t, "GOWORK=off", "GOCACHE="+filepath.Join(base, "build"))
	// Format in working tree without re-staging: pre-commit must still reject the unformatted staged index.
	if _, err := goCommand(t, source, base, "build", "run", "./tools/check", "fmt"); err != nil {
		t.Fatalf("tools/check fmt failed: %v", err)
	}
	out, err := command(t, source, env, "sh", ".githooks/pre-commit")
	if err == nil || !bytes.Contains(out, []byte("unformatted Go files")) || !bytes.Contains(out, []byte("internal/artifacts/bad_fmt.go")) {
		t.Fatalf("pre-commit hook failed to reject staged unformatted file: err=%v\n%s", err, out)
	}
	// Relative TMPDIR must still reject the staged unformatted file instead of skipping checks.
	relTmpDir := filepath.Join(source, "reltmp")
	if err := os.MkdirAll(relTmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".", "reltmp"} {
		relEnv := append(slices.Clone(env), "TMPDIR="+rel)
		if out, err := command(t, source, relEnv, "sh", ".githooks/pre-commit"); err == nil || !bytes.Contains(out, []byte("internal/artifacts/bad_fmt.go")) {
			t.Fatalf("pre-commit hook failed to reject staged unformatted file under TMPDIR=%q: err=%v\n%s", rel, err, out)
		}
	}

	// Re-stage the formatted file, then leave an unrelated unformatted and vet-failing unstaged file,
	// an intent-to-add Go file (git add -N), and an untracked nested .gitattributes in the working tree.
	if _, err := command(t, source, cleanGitEnv(t), "git", "add", "internal/artifacts/bad_fmt.go"); err != nil {
		t.Fatal(err)
	}
	dirtyFile := filepath.Join(source, "internal/text/dirty_wip.go")
	if err := os.WriteFile(dirtyFile, []byte("package text\n\nimport \"fmt\"\n\nfunc   dirtyUnstaged() { fmt.Printf(\"%d\", \"not-an-int\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	intentFile := filepath.Join(source, "internal/text/intent_wip.go")
	if err := os.WriteFile(intentFile, []byte("package text\n\nfunc intentOnly() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, source, cleanGitEnv(t), "git", "add", "-N", "internal/text/intent_wip.go"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "internal/text/.gitattributes"), []byte("* text=auto eol=crlf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, source, env, "sh", ".githooks/pre-commit"); err != nil {
		t.Fatalf("pre-commit hook failed on clean staged tree with dirty worktree / add -N / untracked .gitattributes: %v\n%s", err, out)
	}

	// Stage a formatted file with a go vet error and verify pre-commit rejects it.
	vetFile := filepath.Join(source, "internal/text/bad_vet.go")
	if err := os.WriteFile(vetFile, []byte("package text\n\nimport \"fmt\"\n\nfunc badVet() {\n\tfmt.Printf(\"%d\", \"not-an-int\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, source, cleanGitEnv(t), "git", "add", "internal/text/bad_vet.go"); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, source, env, "sh", ".githooks/pre-commit"); err == nil || !bytes.Contains(out, []byte("bad_vet.go")) {
		t.Fatalf("pre-commit hook failed to reject staged go vet error: err=%v\n%s", err, out)
	}
}

func TestTempGitOperationsPreserveCallerIndex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test runs on POSIX runners")
	}
	root := repository(t)
	base := t.TempDir()
	outer := filepath.Join(base, "outer")
	writeFiles(t, outer, map[string]string{"sentinel.txt": "caller staged content\n"})
	initRepository(t, outer)
	if _, err := command(t, outer, cleanGitEnv(t), "git", "add", "sentinel.txt"); err != nil {
		t.Fatal(err)
	}
	outerIndex := filepath.Join(outer, ".git", "index")
	before, err := os.ReadFile(outerIndex)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate running tests from inside a Git hook with caller repository variables exported.
	t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
	t.Setenv("GIT_WORK_TREE", outer)
	t.Setenv("GIT_INDEX_FILE", outerIndex)

	inner := filepath.Join(base, "inner")
	copyTemplate(t, root, inner)
	initRepository(t, inner)
	if _, err := command(t, inner, cleanGitEnv(t), "git", "add", "."); err != nil {
		t.Fatal(err)
	}
	if err := pack(inner, filepath.Join(base, "proxy")); err != nil {
		t.Fatal(err)
	}
	hookEnv := cleanGitEnv(t, "GOWORK=off", "GOCACHE="+filepath.Join(base, "build"))
	if out, err := command(t, inner, hookEnv, "sh", ".githooks/pre-commit"); err != nil {
		t.Fatalf("pre-commit failed in isolated inner repo: %v\n%s", err, out)
	}

	after, err := os.ReadFile(outerIndex)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("temp git test operations mutated caller GIT_INDEX_FILE")
	}

	// Verify the real pre-commit hook still honors an explicit GIT_INDEX_FILE passed by Git for that repo.
	altIndex := filepath.Join(base, "alt.index")
	altEnv := append(hookEnv, "GIT_INDEX_FILE="+altIndex)
	badFile := filepath.Join(inner, "internal/text/alt_bad.go")
	if err := os.WriteFile(badFile, []byte("package text\n\nfunc   altBad() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := command(t, inner, altEnv, "git", "add", "."); err != nil {
		t.Fatal(err)
	}
	if out, err := command(t, inner, altEnv, "sh", ".githooks/pre-commit"); err == nil || !bytes.Contains(out, []byte("alt_bad.go")) {
		t.Fatalf("pre-commit hook did not honor explicit GIT_INDEX_FILE: err=%v\n%s", err, out)
	}
}

func copyTemplate(t *testing.T, root, source string) {
	t.Helper()
	inputs, err := templateFiles(filepath.Join(root, "template"))
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range inputs {
		dst := filepath.Join(source, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func Example_generationCommand() {
	fmt.Printf("gonew %s@%s example.com/my-app\n", module, version)
	// Output: gonew github.com/samuelj1519/go-template/template@latest example.com/my-app
}
