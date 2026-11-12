package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rojcarranza/cali/internal/dirs"
)

// SCR-14 piece 4: in WSL, `cali sync -g --windows-home --target copilot` installs
// into the Windows home, so VS Code on Windows sees the skills.
func TestWindowsHomeFlag(t *testing.T) {
	repoURL, project := setup(t)
	winHome := filepath.Join(t.TempDir(), "Users", "me")
	if err := os.MkdirAll(winHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run("add", repoURL+"//skills/x", "--target", "copilot"); code != 0 {
		t.Fatalf("add: code=%d out=%q err=%q", code, out, errs)
	}
	if err := os.WriteFile(filepath.Join(project, "g.yaml"), mustRead(t, filepath.Join(project, "cali.yaml")), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	old := dirsFS
	t.Setenv("USER", filepath.Base(winHome))
	dropWindowsPath(t)
	dirsFS = dirs.FS{Exists: pathExists, IsDir: pathIsDir, Glob: func(p string) ([]string, error) {
		if p == "/mnt/*/Users/*" {
			return []string{"/mnt/c/Users/Public", winHome}, nil
		}
		return nil, nil
	}}
	t.Cleanup(func() { dirsFS = old })

	if code, _, errs := run("sync", "--windows-home"); code != 1 || !strings.Contains(errs, "needs -g") {
		t.Fatalf("without -g: code=%d err=%q", code, errs)
	}
	// One non-system profile is found by the glob; Public is skipped.
	if code, out, errs := run("sync", "-g", "--windows-home", "--manifest", filepath.Join(project, "g.yaml"), "--target", "copilot"); code != 0 {
		t.Fatalf("sync: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(winHome, ".copilot", "skills", "x", "SKILL.md")); err != nil {
		t.Fatalf("not installed in the Windows home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".copilot", "skills", "x")); !os.IsNotExist(err) {
		t.Fatal("also installed in the WSL home")
	}

	// SCR-14 piece 2 with piece 4: --prune removes the skill from the Windows home.
	if err := os.WriteFile(filepath.Join(project, "g.yaml"), []byte("version: 1\nskills: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := run("sync", "-g", "--windows-home", "--prune", "--manifest", filepath.Join(project, "g.yaml")); code != 0 || !strings.Contains(out, "pruned x") {
		t.Fatalf("prune: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Lstat(filepath.Join(winHome, ".copilot", "skills", "x")); !os.IsNotExist(err) {
		t.Fatalf("skill still in the Windows home: %v", err)
	}

	// Two profiles, neither named like the user: cali refuses and names CALI_WINDOWS_HOME.
	users := filepath.Join(t.TempDir(), "Users")
	two := []string{filepath.Join(users, "a"), filepath.Join(users, "b")}
	for _, d := range two {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dirsFS.Glob = func(p string) ([]string, error) {
		if p == "/mnt/*/Users/*" {
			return two, nil
		}
		return nil, nil
	}
	if code, _, errs := run("list", "-g", "--windows-home"); code != 1 || !strings.Contains(errs, "could not tell which Windows home is yours") || !strings.Contains(errs, "CALI_WINDOWS_HOME") {
		t.Fatalf("several homes: code=%d err=%q", code, errs)
	}
	t.Setenv("CALI_WINDOWS_HOME", winHome)
	if code, _, errs := run("list", "-g", "--windows-home"); code != 0 {
		t.Fatalf("override: code=%d err=%q", code, errs)
	}
}

// dropWindowsPath keeps a WSL host's appended Windows PATH entries from picking the home.
func dropWindowsPath(t *testing.T) {
	t.Helper()
	var keep []string
	for _, e := range filepath.SplitList(os.Getenv("PATH")) {
		parts := strings.Split(e, "/")
		if (len(parts) > 3 && parts[2] == "Users") || (len(parts) > 4 && parts[3] == "Users") {
			continue
		}
		keep = append(keep, e)
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// SCR-14 piece 3 with piece 4: `doctor -g --windows-home` lists the Windows home's folders, not the project's.
func TestDoctorWindowsHome(t *testing.T) {
	_, _ = setup(t)
	winHome := filepath.Join(t.TempDir(), "Users", "me")
	if err := os.MkdirAll(filepath.Join(winHome, ".copilot", "skills", "w"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(winHome, ".copilot", "skills", "w", "SKILL.md"), []byte("---\nname: w\ndescription: W.\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	old := dirsFS
	t.Setenv("USER", filepath.Base(winHome))
	dropWindowsPath(t)
	dirsFS = dirs.FS{Exists: pathExists, IsDir: pathIsDir, Glob: func(p string) ([]string, error) {
		if p == "/mnt/*/Users/*" {
			return []string{winHome}, nil
		}
		return nil, nil
	}}
	t.Cleanup(func() { dirsFS = old })
	code, out, errs := run("doctor", "-g", "--windows-home")
	if code != 0 || !strings.Contains(out, filepath.Join(winHome, ".copilot", "skills")+" (personal): 1 skills") || strings.Contains(out, "(project): 1") || !strings.Contains(out, "(no project)") {
		t.Fatalf("doctor: code=%d out=%q err=%q", code, out, errs)
	}
}

// A hung interop command whose child keeps stdout open must not outlive the
// deadline: the fallback has to start within about the timeout, not when the
// child exits.
func TestInteropOutputBoundedWhenChildHoldsStdout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := interopOutput(ctx, t.TempDir(), "sh", "-c", "sleep 30; echo late")
	if err == nil {
		t.Fatal("hung command: want an error, got none")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("hung command returned after %v, want about the 200ms deadline", d)
	}
}
