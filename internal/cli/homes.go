package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"

	"github.com/spf13/cobra"

	"github.com/rojcarranza/cali/internal/dirs"
	"github.com/rojcarranza/cali/internal/install"
	"github.com/rojcarranza/cali/internal/render"
)

// homeOverride is the home folder of the current pass of a both-homes run;
// deps uses it instead of the user's home. Empty means no override.
var homeOverride string

// home is one place global skills go.
type home struct {
	Label string // "wsl" or "windows"
	Dir   string
}

// wslHomes returns the two homes that -g commands cover after cali setup in
// WSL (ADR 0013): the WSL home and the Windows home that setup saved. It
// returns nil, meaning one pass in the home deps picks, outside WSL, without
// -g, with --windows-home (which asks for the Windows home alone) and when
// setup saved no Windows home or the folder is gone.
func wslHomes(global bool) []home {
	if !global || windowsHome || runtime.GOOS != "linux" || os.Getenv("WSL_DISTRO_NAME") == "" {
		return nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	ds := dirs.Resolve(runtime.GOOS, os.Getenv, h, dirsFS)
	w := dirs.SavedWindowsHome(ds.Data)
	if w == "" || w == h || !dirsFS.IsDir(w) {
		return nil
	}
	return []home{{"wsl", h}, {"windows", w}}
}

// wrapBothHomes makes the named commands run once per home when wslHomes
// says so. Text output gets a heading per home; with --json the arrays in the
// answers are joined and each row gets a "home" field.
func wrapBothHomes(root *cobra.Command, out *swapWriter, global *bool, names ...string) {
	for _, c := range root.Commands() {
		if !slices.Contains(names, c.Name()) {
			continue
		}
		orig := c.RunE
		c.RunE = func(cmd *cobra.Command, args []string) error {
			g := *global
			if !g && (c.Name() == "load" || c.Name() == "unload") && len(args) > 0 {
				if d, err := deps(out); err == nil { // flag-free load falls back to the global scope
					g = install.LoadIsGlobal(d, args)
					if !g && len(wslHomes(true)) > 0 {
						for _, a := range args { // some global, some project: one pass would miss a home
							if install.LoadIsGlobal(d, []string{a}) {
								return errors.New("these names are in different scopes (some in this project, some only global); run " + c.Name() + " for each scope separately")
							}
						}
					}
				}
			}
			homes := wslHomes(g)
			if len(homes) == 0 {
				return orig(cmd, args)
			}
			defer func() { homeOverride = "" }()
			// Each pass starts from the same cali.yaml and cali.lock, so that
			// remove, update and sync --prune act on both homes; the files
			// end as the first pass left them. Idempotent commands need no reset.
			var shared []fileState
			if c.Name() == "sync" || c.Name() == "update" || c.Name() == "remove" {
				shared = snapshotShared(out, c.Name() == "sync")
			}
			jsonOut := false
			if f := cmd.Flags().Lookup("json"); f != nil && f.Value.String() == "true" {
				jsonOut = true
			}
			merged := map[string][]any{}
			var firstErr error
			var afterFirst []fileState
			sawJSON := false
			for i, h := range homes {
				if i == 1 {
					afterFirst = snapshot(shared)
					restore(shared)
				}
				homeOverride = h.Dir
				var err error
				if jsonOut {
					var buf bytes.Buffer
					saved := out.w
					out.w = &buf
					err = orig(cmd, args)
					out.w = saved
					if t := bytes.TrimSpace(buf.Bytes()); len(t) > 0 && t[0] != '{' { // such as update --apply: text, not JSON
						_, _ = fmt.Fprintf(out, "== %s home: %s ==\n%s", h.Label, h.Dir, buf.String())
					} else if jerr := mergeJSON(&buf, h.Label, merged); jerr != nil && err == nil {
						err = jerr
						sawJSON = true
					} else if len(t) > 0 {
						sawJSON = true
					}
				} else {
					_, _ = fmt.Fprintf(out, "== %s home: %s ==\n", h.Label, h.Dir)
					err = orig(cmd, args)
				}
				if err != nil && !isSoft(err) && (c.Name() == "load" || c.Name() == "unload") {
					if firstErr == nil || isSoft(firstErr) {
						firstErr = err
					}
					break // a lookup that failed would only fail again, with the same output
				}
				if err != nil && (firstErr == nil || isSoft(firstErr) && !isSoft(err)) {
					firstErr = err
				}
			}
			if afterFirst != nil {
				if after := snapshot(shared); after != nil && !sameFiles(after, afterFirst) {
					_, _ = fmt.Fprintln(warnOut, "warning: the two homes ended in different states (an edited folder was kept in one of them); the cali.yaml and cali.lock of the "+homes[0].Label+" home stay. Check both with: cali status -g")
				}
				restore(afterFirst)
			}
			if jsonOut && sawJSON {
				if err := render.WriteJSON(out, merged); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return firstErr
		}
	}
}

// fileState is a file's content at some moment; data is nil when it did not exist.
type fileState struct {
	path string
	data []byte
}

// snapshotShared records the global manifest and lock as they are now.
func snapshotShared(out io.Writer, isSync bool) []fileState {
	d, err := deps(out)
	if err != nil {
		return nil
	}
	d.Global = true
	if isSync && useProjectManifestForGlobal(&d, true) != nil {
		return nil
	}
	loc, err := install.Locate(d, true)
	if err != nil {
		return nil
	}
	return snapshot([]fileState{{path: loc.Manifest}, {path: loc.LockPath}})
}

// snapshot reads the files; it returns nil, so that nothing is reset later,
// when one exists but cannot be read.
func snapshot(fs []fileState) []fileState {
	out := make([]fileState, len(fs))
	for i, f := range fs {
		out[i].path = f.path
		b, err := os.ReadFile(f.path)
		switch {
		case err == nil:
			out[i].data = b
		case !errors.Is(err, os.ErrNotExist):
			return nil
		}
	}
	return out
}

func sameFiles(a, b []fileState) bool {
	return slices.EqualFunc(a, b, func(x, y fileState) bool {
		return x.path == y.path && bytes.Equal(x.data, y.data) && (x.data == nil) == (y.data == nil)
	})
}

// restore writes the recorded content back, or removes a file that was absent.
func restore(fs []fileState) {
	for _, f := range fs {
		if f.data == nil {
			_ = os.Remove(f.path)
		} else {
			_ = os.WriteFile(f.path, f.data, 0o644)
		}
	}
}

// mergeJSON adds the arrays of one pass's JSON answer to merged, marking each
// object row with its home. Other fields are not kept.
func mergeJSON(r io.Reader, label string, merged map[string][]any) error {
	var doc map[string]json.RawMessage
	dec := json.NewDecoder(r)
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	for k, raw := range doc {
		var rows []any
		if json.Unmarshal(raw, &rows) != nil {
			continue
		}
		if _, ok := merged[k]; !ok {
			merged[k] = []any{}
		}
		for _, r := range rows {
			if m, ok := r.(map[string]any); ok {
				m["home"] = label
			}
			merged[k] = append(merged[k], r)
		}
	}
	return nil
}

// swapWriter writes to w, which a both-homes run points at a buffer to collect
// one pass's JSON.
type swapWriter struct{ w io.Writer }

func (s *swapWriter) Write(p []byte) (int, error) { return s.w.Write(p) }

// unwrap returns the writer a swapWriter writes to, so a terminal is still found.
func unwrap(w io.Writer) io.Writer {
	if s, ok := w.(*swapWriter); ok {
		return s.w
	}
	return w
}

// isSoft is an error that only says the work found something to report, which
// a real failure of another pass outranks.
func isSoft(err error) bool {
	return errors.Is(err, install.ErrSkipped) || errors.Is(err, errFindings)
}
