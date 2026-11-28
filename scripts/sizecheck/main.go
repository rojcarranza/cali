// Command sizecheck fails the gate when a code file passes 1,000 lines and is
// not on .baseline-long-files, or when a listed file grows past the count the
// list gives it. A listed file may shrink; the check then asks for the list to
// be updated.
//
// It keeps the list format, the code-file rules, the messages and the exit
// codes of the `baseline size` command, so the list reads the same in every
// project that keeps one, and it uses only the standard library so the gate
// needs nothing but Go on any computer.
//
// Usage: go run ./scripts/sizecheck [project]
//
// Exit codes: 0 ok, 1 a new or grown file over the limit, 2 a usage error.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	limit    = 1000
	listFile = ".baseline-long-files"
)

var codeExtensions = map[string]bool{
	".swift": true, ".go": true, ".py": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true,
	".mjs": true, ".sh": true, ".bash": true, ".nix": true, ".rs": true, ".kt": true, ".java": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".m": true, ".rb": true,
}

// Dependency, build and bundle output never counts as project-written code.
var (
	skippedParts = map[string]bool{
		"node_modules": true, "vendor": true, "dist": true, "build": true, "Pods": true,
		".build": true, "DerivedData": true, "third_party": true,
	}
	skippedSuffixes = []string{".min.js", ".bundle.js", ".pb.go", ".generated.swift"}
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	code, text := report(args)
	if _, err := io.WriteString(out, text); err != nil {
		return 2
	}
	return code
}

func report(args []string) (int, string) {
	if len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "-")) {
		return 2, "usage: go run ./scripts/sizecheck [project]\n"
	}
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}
	over, problems, notes, err := measure(dir)
	if err != nil {
		return 2, "error: " + err.Error() + "\n"
	}
	var lines []string
	for _, p := range problems {
		lines = append(lines, "fail: "+p)
	}
	for _, n := range notes {
		lines = append(lines, "note: "+n)
	}
	lines = append(lines, fmt.Sprintf("size: %d files over %d lines, %d problems", len(over), limit, len(problems)))
	code := 0
	if len(problems) > 0 {
		lines = append(lines, "next: split the file; listed files may shrink but never grow")
		code = 1
	}
	return code, strings.Join(lines, "\n") + "\n"
}

// measure returns the code files over the limit with their line counts, the
// problems that fail the check and the notes that ask for a list update.
func measure(dir string) (map[string]int, []string, []string, error) {
	root, err := projectRoot(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	listed, err := readList(root)
	if err != nil {
		return nil, nil, nil, err
	}
	files, err := codeFiles(root)
	if err != nil {
		return nil, nil, nil, err
	}
	over := map[string]int{}
	for _, rel := range files {
		n, err := lineCount(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, nil, nil, err
		}
		if n > limit {
			over[rel] = n
		}
	}
	var problems, notes []string
	for _, rel := range sortedKeys(over) {
		n := over[rel]
		was, ok := listed[rel]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("%s has %d lines and is not on the list", rel, n))
		case n > was:
			problems = append(problems, fmt.Sprintf("%s grew from %d to %d lines", rel, was, n))
		case n < was:
			notes = append(notes, fmt.Sprintf("%s shrank from %d to %d lines; update the list", rel, was, n))
		}
	}
	for _, rel := range sortedKeys(listed) {
		if _, ok := over[rel]; !ok {
			notes = append(notes, fmt.Sprintf("%s is under the limit or gone; remove it from the list", rel))
		}
	}
	return over, problems, notes, nil
}

// projectRoot insists on the top of a working copy because list paths and git
// paths are both relative to it; from a subfolder no listed path would match.
func projectRoot(dir string) (string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("not a folder: %s", dir)
	}
	top, err := git(root, "rev-parse", "--show-toplevel")
	if errors.Is(err, exec.ErrNotFound) {
		return "", err
	}
	notTop := fmt.Errorf("not the top of a git working copy: %s", root)
	if err != nil {
		return "", notTop
	}
	// SameFile, not a path comparison: git may spell the path with other
	// letter case, slashes or symlinks resolved, as on Windows and macOS.
	topInfo, err := os.Stat(strings.TrimRight(top, "\r\n"))
	if err != nil || !os.SameFile(info, topInfo) {
		return "", notTop
	}
	return root, nil
}

// codeFiles lists tracked files and untracked files that are not ignored, so a
// new file fails the check before anyone commits it.
func codeFiles(root string) ([]string, error) {
	out, err := git(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var files []string
	for _, rel := range strings.Split(out, "\x00") {
		if rel == "" || seen[rel] || !isCode(rel) {
			continue
		}
		seen[rel] = true
		// A file deleted from the working copy is still in the index.
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, rel)
	}
	sort.Strings(files)
	return files, nil
}

func isCode(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if skippedParts[part] {
			return false
		}
	}
	for _, suffix := range skippedSuffixes {
		if strings.HasSuffix(rel, suffix) {
			return false
		}
	}
	return codeExtensions[path.Ext(rel)]
}

// lineCount counts a last line without a newline as a line, as an editor does.
func lineCount(name string) (int, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return 0, err
	}
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n, nil
}

// readList reads path, tab, line count entries. A line in any other shape is
// skipped, which leaves its file unlisted, so a typo fails the check rather
// than letting a file grow.
func readList(root string) (map[string]int, error) {
	listed := map[string]int{}
	data, err := os.ReadFile(filepath.Join(root, listFile))
	if errors.Is(err, fs.ErrNotExist) {
		return listed, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		tab := strings.LastIndex(line, "\t")
		if tab <= 0 {
			continue
		}
		count := strings.TrimSpace(line[tab+1:])
		if count == "" || strings.Trim(count, "0123456789") != "" {
			continue
		}
		n, err := strconv.Atoi(count)
		if err != nil {
			continue
		}
		listed[line[:tab]] = n
	}
	return listed, nil
}

func git(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
