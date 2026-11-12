package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"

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
		if !contains(names, c.Name()) {
			continue
		}
		orig := c.RunE
		c.RunE = func(cmd *cobra.Command, args []string) error {
			g := *global
			if !g && (c.Name() == "load" || c.Name() == "unload") && len(args) > 0 {
				if d, err := deps(out); err == nil { // flag-free load falls back to the global scope
					g = install.LoadIsGlobal(d, args)
				}
			}
			homes := wslHomes(g)
			if len(homes) == 0 {
				return orig(cmd, args)
			}
			defer func() { homeOverride = "" }()
			jsonOut := false
			if f := cmd.Flags().Lookup("json"); f != nil && f.Value.String() == "true" {
				jsonOut = true
			}
			merged := map[string][]any{}
			var firstErr error
			for _, h := range homes {
				homeOverride = h.Dir
				var err error
				if jsonOut {
					var buf bytes.Buffer
					saved := out.w
					out.w = &buf
					err = orig(cmd, args)
					out.w = saved
					if jerr := mergeJSON(&buf, h.Label, merged); jerr != nil && err == nil {
						err = jerr
					}
				} else {
					_, _ = fmt.Fprintf(out, "== %s home: %s ==\n", h.Label, h.Dir)
					err = orig(cmd, args)
				}
				if err != nil && (firstErr == nil || errors.Is(firstErr, install.ErrSkipped)) {
					firstErr = err
				}
			}
			if jsonOut {
				if err := render.WriteJSON(out, merged); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return firstErr
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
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
