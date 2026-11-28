package main

// Intent source for every test here: the project owner's ask for a 1,000-line
// limit per code file, where a file on .baseline-long-files may shrink but
// never grow. Expected messages are the `baseline size` command's.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// project makes an empty git working copy that reads no global or system git
// config, so a personal excludes file cannot hide a fixture file.
func project(t *testing.T) string {
	t.Helper()
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, data string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lines(n int) string { return strings.Repeat("x\n", n) }

func check(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := run(args, &out)
	return code, out.String()
}

func wantRun(t *testing.T, dir string, wantCode int, wantLines ...string) {
	t.Helper()
	code, out := check(t, dir)
	if code != wantCode {
		t.Errorf("exit code = %d, want %d; output:\n%s", code, wantCode, out)
	}
	for _, line := range wantLines {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("output lacks %q; output:\n%s", line, out)
		}
	}
}

func TestNewCodeFileOverTheLimitFails(t *testing.T) {
	dir := project(t)
	write(t, dir, "ok.go", lines(1000))
	wantRun(t, dir, 0, "size: 0 files over 1000 lines, 0 problems")

	write(t, dir, "big.go", lines(1001))
	wantRun(t, dir, 1,
		"fail: big.go has 1001 lines and is not on the list",
		"size: 1 files over 1000 lines, 1 problems",
		"next: split the file; listed files may shrink but never grow")
}

func TestListedFileMayShrinkButNeverGrow(t *testing.T) {
	dir := project(t)
	write(t, dir, "internal/big.go", lines(1100))
	write(t, dir, ".baseline-long-files", "# Code files over the size limit when this list was written: path, tab, lines.\n"+
		"# A listed file may shrink but not grow. Remove a line when its file is under the limit.\n"+
		"internal/big.go\t1100\n")
	gitIn(t, dir, "add", "-A")
	wantRun(t, dir, 0, "size: 1 files over 1000 lines, 0 problems")

	write(t, dir, "internal/big.go", lines(1101))
	wantRun(t, dir, 1, "fail: internal/big.go grew from 1100 to 1101 lines")

	write(t, dir, "internal/big.go", lines(1050))
	wantRun(t, dir, 0, "note: internal/big.go shrank from 1100 to 1050 lines; update the list")
}

func TestListedFileUnderTheLimitOrGoneAsksToBeRemoved(t *testing.T) {
	dir := project(t)
	write(t, dir, "small.go", lines(900))
	write(t, dir, ".baseline-long-files", "small.go\t1200\r\ngone.go\t1300\r\n")
	wantRun(t, dir, 0,
		"note: gone.go is under the limit or gone; remove it from the list",
		"note: small.go is under the limit or gone; remove it from the list",
		"size: 0 files over 1000 lines, 0 problems")
}

func TestEveryLineCounts(t *testing.T) {
	for name, data := range map[string]string{
		"last line without a newline": lines(1000) + "y",
		"Windows line endings":        strings.Repeat("x\r\n", 1001),
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t)
			write(t, dir, "big.go", data)
			wantRun(t, dir, 1, "fail: big.go has 1001 lines and is not on the list")
		})
	}
}

func TestOnlyProjectCodeCounts(t *testing.T) {
	dir := project(t)
	write(t, dir, ".gitignore", "out/\n")
	for _, rel := range []string{
		"docs/long.md", "Makefile", "vendor/dep.go", "node_modules/dep/index.js", "third_party/lib.c",
		"web/app.min.js", "api/api.pb.go", "out/generated.go",
	} {
		write(t, dir, rel, lines(2000))
	}
	wantRun(t, dir, 0, "size: 0 files over 1000 lines, 0 problems")
}

func TestOutsideTheTopOfAWorkingCopyIsAUsageError(t *testing.T) {
	dir := project(t)
	write(t, dir, "sub/big.go", lines(2000))
	plain := t.TempDir()
	for name, target := range map[string]string{"subfolder": filepath.Join(dir, "sub"), "not a working copy": plain} {
		t.Run(name, func(t *testing.T) {
			code, out := check(t, target)
			if code != 2 || !strings.HasPrefix(out, "error: not the top of a git working copy: ") {
				t.Errorf("exit code = %d, output:\n%s\nwant exit code 2 and a usage error", code, out)
			}
		})
	}
}
