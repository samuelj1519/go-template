// Command template-tests prepares a local Go module proxy for native gonew.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	module  = "github.com/samuelj1519/go-template/template"
	gonew   = "golang.org/x/tools/cmd/gonew@v0.52.0"
	version = "latest"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "pack" {
		fmt.Fprintln(os.Stderr, "usage: go -C tools/template-tests run . pack")
		os.Exit(1)
	}
	if err := pack("../../template", "../../artifacts/proxy"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func files(root string) (map[string][]byte, error) {
	result := make(map[string][]byte)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("template symlink rejected: %s", rel)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("nonregular template input: %s", rel)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		result[filepath.ToSlash(rel)] = data
		return nil
	})
	return result, err
}

func templateFiles(root string) (map[string][]byte, error) {
	names, err := gitFiles(root)
	if err != nil {
		return nil, err
	}
	return listedFiles(root, names)
}

func pack(input, proxy string) error {
	inputs, err := templateFiles(input)
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return errors.New("empty template")
	}
	if !bytes.HasPrefix(inputs["go.mod"], []byte("module "+module+"\n")) {
		return errors.New("template module identity mismatch")
	}
	var names []string
	for name := range inputs {
		names = append(names, name)
	}
	sort.Strings(names)
	localVersion := inputVersion(inputs, names)
	archive, err := moduleArchive(inputs, names, localVersion)
	if err != nil {
		return err
	}
	info, err := json.Marshal(map[string]string{"Version": localVersion, "Time": "2026-11-14T00:00:00Z"})
	if err != nil {
		return err
	}
	outputs := map[string][]byte{localVersion + ".zip": archive, localVersion + ".mod": inputs["go.mod"], localVersion + ".info": info, "list": []byte(localVersion + "\n")}
	if err := writeProxy(proxy, outputs, info); err != nil {
		return err
	}
	fmt.Println("Local module proxy:", filepath.Clean(proxy), localVersion)
	return nil
}

func writeProxy(proxy string, outputs map[string][]byte, info []byte) error {
	path := filepath.Join(proxy, filepath.FromSlash(module), "@v")
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	for name, data := range outputs {
		if err := os.WriteFile(filepath.Join(path, name), data, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(filepath.Dir(path), "@latest"), info, 0o644)
}

func inputVersion(inputs map[string][]byte, names []string) string {
	var data []byte
	for _, name := range names {
		data = fmt.Appendf(data, "%d:%s%d:", len(name), name, len(inputs[name]))
		data = append(data, inputs[name]...)
	}
	hash := sha256.Sum256(data)
	return fmt.Sprintf("v0.0.0-20261114000000-%x", hash[:6])
}

func moduleArchive(inputs map[string][]byte, names []string, version string) ([]byte, error) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, name := range names {
		entry, err := writer.Create(module + "@" + version + "/" + name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(inputs[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

func gitLocalEnvVars() (map[string]bool, error) {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		return nil, fmt.Errorf("list local git env vars: %w", err)
	}
	vars := make(map[string]bool)
	for _, name := range strings.Fields(string(out)) {
		vars[strings.ToUpper(name)] = true
	}
	vars["GIT_QUARANTINE_PATH"] = true
	return vars, nil
}

func isolatedGitEnv(env []string) ([]string, error) {
	localVars, err := gitLocalEnvVars()
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if ok && localVars[strings.ToUpper(key)] {
			continue
		}
		filtered = append(filtered, kv)
	}
	return filtered, nil
}

func gitOutput(root string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("%w: %s", err, exitErr.Stderr)
		}
		return nil, err
	}
	return out, nil
}

func gitFiles(root string) ([]string, error) {
	env, err := isolatedGitEnv(os.Environ())
	if err != nil {
		return nil, err
	}
	deletedData, err := gitOutput(root, env, "ls-files", "-d", "-z")
	if err != nil {
		return nil, fmt.Errorf("list deleted files: %w", err)
	}
	deleted := make(map[string]bool)
	for _, name := range bytes.Split(deletedData, []byte{0}) {
		if len(name) != 0 {
			deleted[string(name)] = true
		}
	}
	data, err := gitOutput(root, env, "ls-files", "-c", "-o", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("list repository files: %w", err)
	}
	var names []string
	for _, name := range bytes.Split(data, []byte{0}) {
		if len(name) != 0 && !deleted[string(name)] {
			names = append(names, string(name))
		}
	}
	return names, nil
}

func listedFiles(root string, names []string) (map[string][]byte, error) {
	if err := validateArchiveInputs(names); err != nil {
		return nil, err
	}
	inputs := make(map[string][]byte)
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("template input is not a regular file: %s", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		inputs[name] = data
	}
	return inputs, nil
}

func validateArchiveInputs(names []string) error {
	for _, name := range names {
		if name == ".hg_archival.txt" {
			return fmt.Errorf("template archive-omitted file rejected: %s", name)
		}
		if name != "go.mod" && strings.EqualFold(path.Base(name), "go.mod") {
			return fmt.Errorf("template nested or non-canonical go.mod rejected: %s", name)
		}
		if isVendoredArchivePath(name) {
			return fmt.Errorf("template vendored path rejected: %s", name)
		}
		if err := checkModuleFilePath(name); err != nil {
			return fmt.Errorf("template invalid module file path %q: %w", name, err)
		}
	}
	return nil
}

func checkModuleFilePath(name string) error {
	if !utf8.ValidString(name) || name == "" || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "//") {
		return errors.New("malformed path")
	}
	for elem := range strings.SplitSeq(name, "/") {
		if elem == "" || strings.Count(elem, ".") == len(elem) || strings.HasSuffix(elem, ".") {
			return fmt.Errorf("invalid path element %q", elem)
		}
		for _, r := range elem {
			if !moduleFileRuneOK(r) {
				return fmt.Errorf("invalid char %q", r)
			}
		}
		short, _, _ := strings.Cut(elem, ".")
		if isReservedWindowsName(short) {
			return fmt.Errorf("reserved Windows name %q", short)
		}
	}
	return nil
}

func moduleFileRuneOK(r rune) bool {
	if unicode.IsLetter(r) || ('0' <= r && r <= '9') {
		return true
	}
	return strings.ContainsRune(" !#$%&()+,-.=@[]^_{}~", r)
}

func isReservedWindowsName(name string) bool {
	switch strings.ToUpper(name) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func isVendoredArchivePath(name string) bool {
	if name == "vendor/modules.txt" {
		return true
	}
	if rest, ok := strings.CutPrefix(name, "vendor/"); ok {
		return strings.Contains(rest, "/")
	}
	if _, rest, ok := strings.Cut(name, "/vendor/"); ok {
		return strings.Contains(rest, "/")
	}
	return false
}

func rewriteModule(name string, data []byte, sourceModule, destinationModule string) ([]byte, error) {
	if name == "go.mod" {
		return bytes.Replace(data, []byte("module "+sourceModule+"\n"), []byte("module "+destinationModule+"\n"), 1), nil
	}
	if !strings.HasSuffix(name, ".go") {
		return data, nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, data, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	for i := len(file.Imports) - 1; i >= 0; i-- {
		item := file.Imports[i]
		path, err := strconv.Unquote(item.Path.Value)
		if err != nil {
			return nil, err
		}
		if path != sourceModule && !strings.HasPrefix(path, sourceModule+"/") {
			continue
		}
		start, end := fset.Position(item.Path.Pos()).Offset, fset.Position(item.Path.End()).Offset
		replacement := strconv.Quote(destinationModule + strings.TrimPrefix(path, sourceModule))
		data = append(append(append([]byte{}, data[:start]...), replacement...), data[end:]...)
	}
	return data, nil
}

func proxyURL(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}
