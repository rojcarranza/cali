// Package cli holds the cali command tree (cobra, ADR 0003). Output is plain
// text; styled output comes later.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/dirs"
	"github.com/rojcarranza/cali/internal/install"
	"github.com/rojcarranza/cali/internal/manifest"
	"github.com/rojcarranza/cali/internal/targets"
)

// version is printed by --version.
var version = "dev"

// buildVersion names the build when version was not set by hand: the commit
// for a checkout built with make install, the module version (a tag or a
// pseudo-version that ends in the commit) for go install.
func buildVersion(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return "dev"
	}
	var rev string
	dirty := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	switch {
	case rev != "" && dirty:
		return rev + "-dirty"
	case rev != "":
		return rev
	case info.Main.Version != "" && info.Main.Version != "(devel)":
		return info.Main.Version
	}
	return "dev"
}

func init() {
	if version == "dev" {
		version = buildVersion(debug.ReadBuildInfo())
	}
}

// updateCommand is how a user gets a newer cali.
const updateCommand = "go install github.com/rojcarranza/cali/cmd/cali@latest"

// allowFileScheme admits file:// sources. Only tests set it.
var allowFileScheme = false

// warnOut receives warnings; Execute points it at its stderr.
var warnOut io.Writer = os.Stderr

// dirsFS is what dirs asks the file system. Tests replace it.
var dirsFS = dirs.FS{Exists: pathExists, Glob: filepath.Glob, IsDir: pathIsDir, Profile: windowsProfile}

// jsonRequested is set by Execute when args hold --json.
var jsonRequested bool

// manifestPath is the persistent --manifest flag; newRoot resets it to "" for each run.
var manifestPath string

// windowsHome is the persistent --windows-home flag; newRoot resets it for each run.
var windowsHome bool

// Execute runs cali with args (without the program name) and returns the exit code.
func Execute(args []string, out, errw io.Writer) int {
	warnOut = errw
	agentMode, ranCommand = wantsAgent(args), false
	jsonRequested = slices.ContainsFunc(args, func(a string) bool { return a == "--json" || strings.HasPrefix(a, "--json=") })
	root := newRoot(out)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(errw)
	if err := root.ExecuteContext(context.Background()); err != nil {
		if !errors.Is(err, errFindings) && !errors.Is(err, install.ErrSkipped) { // already reported on stdout
			_, _ = fmt.Fprintln(errw, "cali: "+err.Error())
			var uf *manifest.UnknownFieldError
			if errors.As(err, &uf) {
				_, _ = fmt.Fprintf(errw, "cali %s may be older than the cali that wrote it; update with: %s\n", version, updateCommand)
			}
		}
		if agentMode && !ranCommand {
			return exitUsage
		}
		return 1
	}
	return 0
}

func newRoot(out0 io.Writer) *cobra.Command {
	// Only a --json run in WSL can need the swap (homes.go); every other run
	// keeps the real writer, so terminals render as before.
	sw := &swapWriter{w: out0}
	out := out0
	if jsonRequested && os.Getenv("WSL_DISTRO_NAME") != "" {
		out = sw
	}
	windowsHome = false
	var global, agent bool
	root := &cobra.Command{
		Use:           "cali",
		Short:         "Install and manage AI agent skills from git repositories",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	agentRun := agentPreRun(&agent)
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if err := agentRun(cmd, args); err != nil {
			return err
		}
		if windowsHome && !global {
			return errors.New("--windows-home needs -g")
		}
		return nil
	}
	root.PersistentFlags().BoolVar(&windowsHome, "windows-home", false, "with -g in WSL, install into your Windows home instead of the WSL one")
	root.SetVersionTemplate("cali {{.Version}}\n")
	root.PersistentFlags().BoolVarP(&global, "global", "g", false, "use the global scope (your home folder) instead of the project")
	root.PersistentFlags().BoolVar(&agent, agentFlagName, false, "agent mode: never prompt, exit 2 on usage errors, print totals and next steps (or set CALI_AGENT=1)")
	root.PersistentFlags().StringVar(&manifestPath, "manifest", "", "use this manifest file; the lock sits next to it (in project scope its folder is the project root)")

	root.AddCommand(&cobra.Command{
		Use:   "init",
		Short: "Create cali.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := deps(out)
			if err != nil {
				return err
			}
			p, err := install.Init(d, global)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "created %s\n", p)
			return err
		},
	})

	var req install.AddRequest
	add := &cobra.Command{
		Use:   "add <spec>",
		Short: "Install a skill from a git repository",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := deps(out)
			if err != nil {
				return err
			}
			req.Spec = args[0]
			req.Global = global
			_, err = install.Add(cmd.Context(), d, req)
			return err
		},
	}
	add.Flags().StringVar(&req.Skill, "skill", "", "install the skill with this name when the repo has several")
	add.Flags().BoolVar(&req.All, "all", false, "install every skill in the repo")
	add.Flags().StringSliceVar(&req.Targets, "target", nil, "target to install into: claude or copilot (repeatable)")
	add.Flags().BoolVar(&req.Adopt, "adopt", false, "take over an existing folder that is not managed by Cali, as is")
	root.AddCommand(add, newListCmd(out, &global), newShowCmd(out, &global), newStatusCmd(out, &global),
		newSyncCmd(out, &global), newRemoveCmd(out, &global), newFindCmd(out, &global), newUpdateCmd(out, &global), newImportCmd(out, &global), newDoctorCmd(out, &global), newCatalogCmd(out, &global))
	root.AddCommand(newLoadCmds(out, &global)...)
	root.AddCommand(newSetupCmd(out))
	wrapBothHomes(root, sw, &global, "load", "unload", "sync", "update", "status", "list", "remove")
	root.AddCommand(newMCPCmd(&global))
	return root
}

// targetFlag adds --target to cmd; targetsOf validates it.
func targetFlag(cmd *cobra.Command, v *[]string) {
	cmd.Flags().StringSliceVar(v, "target", nil, "act on this target only: claude or copilot (repeatable)")
}

func validTargets(ts []string) error {
	for _, t := range ts {
		if _, err := targets.Dir(t, targets.Global, "", ""); err != nil {
			return err
		}
	}
	return nil
}

func deps(out io.Writer) (install.Deps, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return install.Deps{}, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return install.Deps{}, err
	}
	ds := dirs.Resolve(runtime.GOOS, os.Getenv, home, dirsFS)
	if homeOverride != "" {
		ds.Home = homeOverride // one pass of a both-homes run (homes.go)
	} else if windowsHome && runtime.GOOS != "windows" { // cali.exe already uses the Windows home
		wh, err := dirs.WindowsHome(os.Getenv, dirsFS)
		if err != nil {
			return install.Deps{}, err
		}
		ds.Home = wh
	}
	warn := warnOut
	return install.Deps{
		Dirs: ds,
		GlobalConfig: sync.OnceValue(func() string { // globs the Windows drive in WSL, so only on use
			dir, note := dirs.WSLConfig(os.Getenv, ds.Config, dirsFS)
			if note != "" {
				_, _ = fmt.Fprintf(warn, "warning: %s\n", note)
			}
			return dir
		}),
		Stdout:          out,
		Getenv:          os.Getenv,
		GhToken:         sync.OnceValues(ghToken), // at most one gh run per command
		AllowFileScheme: allowFileScheme,
		Cwd:             cwd,
		Manifest:        manifestPath,
		Warn:            warn,
	}, nil
}

// ghToken asks the GitHub CLI for its github.com token, the only host Cali
// sends a token to; any failure means no token. Without --hostname gh prints
// its default host's token, which may be a GHE.com host's that github.com
// rejects (issue #102). A var so tests can count runs.
var ghToken = func() (string, error) {
	b, err := exec.Command("gh", "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func pathIsDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// windowsProfile asks Windows for %USERPROFILE% through WSL interop and maps it
// to a WSL path. It returns "" when interop is off, cmd.exe is missing or it
// does not answer within a few seconds.
func windowsProfile() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// cmd.exe warns about UNC paths when started elsewhere than /mnt/c.
	out, err := interopOutput(ctx, "/mnt/c", "cmd.exe", "/c", "echo %USERPROFILE%")
	if err != nil {
		return ""
	}
	win := strings.TrimSpace(string(out))
	if win == "" || strings.Contains(win, "%") {
		return ""
	}
	if b, err := interopOutput(ctx, "", "wslpath", "-u", win); err == nil {
		return strings.TrimSpace(string(b))
	}
	if len(win) > 2 && win[1] == ':' {
		return "/mnt/" + strings.ToLower(win[:1]) + strings.ReplaceAll(win[2:], `\`, "/")
	}
	return ""
}

// interopOutput runs an interop command bounded by ctx. WaitDelay closes the
// output pipe soon after the kill, so a child that inherited stdout cannot keep
// Output waiting past the deadline.
func interopOutput(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 500 * time.Millisecond
	return cmd.Output()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
