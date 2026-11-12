package dirs

import (
	"path"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func check(t *testing.T, got, want Dirs) {
	t.Helper()
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestResolveUnix(t *testing.T) {
	want := Dirs{
		Config: "/h/.config/cali",
		Data:   "/h/.local/share/cali",
		Cache:  "/h/.cache/cali",
		Home:   "/h",
	}
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			check(t, Resolve(goos, envOf(nil), "/h", FS{}), want)
		})
	}
}

func TestResolveXDG(t *testing.T) {
	env := envOf(map[string]string{
		"XDG_CONFIG_HOME": "/x/c",
		"XDG_DATA_HOME":   "/x/d",
		"XDG_CACHE_HOME":  "/x/k",
	})
	check(t, Resolve("linux", env, "/h", FS{}), Dirs{
		Config: "/x/c/cali",
		Data:   "/x/d/cali",
		Cache:  "/x/k/cali",
		Home:   "/h",
	})
}

func TestResolveCaliOverrides(t *testing.T) {
	env := envOf(map[string]string{
		"CALI_CONFIG_DIR": "/o/c",
		"CALI_DATA_DIR":   "/o/d",
		"CALI_CACHE_DIR":  "/o/k",
		"XDG_CONFIG_HOME": "/x/c",
		"XDG_DATA_HOME":   "/x/d",
		"XDG_CACHE_HOME":  "/x/k",
	})
	check(t, Resolve("linux", env, "/h", FS{}), Dirs{
		Config: "/o/c",
		Data:   "/o/d",
		Cache:  "/o/k",
		Home:   "/h",
	})
}

func TestResolveWindows(t *testing.T) {
	env := envOf(map[string]string{
		"APPDATA":      `C:\A`,
		"LOCALAPPDATA": `C:\L`,
	})
	check(t, Resolve("windows", env, `C:\Users\r`, FS{}), Dirs{
		Config: `C:\Users\r\.config\cali`,
		Data:   `C:\L\cali\data`,
		Cache:  `C:\L\cali\cache`,
		Home:   `C:\Users\r`,
	})
}

func TestResolveWindowsOverrides(t *testing.T) {
	env := envOf(map[string]string{
		"APPDATA":        `C:\A`,
		"LOCALAPPDATA":   `C:\L`,
		"CALI_DATA_DIR":  `D:\data`,
		"CALI_CACHE_DIR": `D:\cache`,
	})
	check(t, Resolve("windows", env, `C:\Users\r`, FS{}), Dirs{
		Config: `C:\Users\r\.config\cali`,
		Data:   `D:\data`,
		Cache:  `D:\cache`,
		Home:   `C:\Users\r`,
	})
}

// fsOf reports the listed paths as existing and globs to matches.
func fsOf(existing []string, matches ...string) FS {
	set := map[string]bool{}
	for _, p := range existing {
		set[p] = true
	}
	return FS{
		Exists: func(p string) bool { return set[p] },
		Glob: func(pattern string) ([]string, error) {
			var out []string
			for _, m := range matches {
				if ok, _ := path.Match(pattern, m); ok {
					out = append(out, m)
				}
			}
			return out, nil
		},
	}
}

func TestWSLConfigFallback(t *testing.T) {
	env := envOf(map[string]string{"WSL_DISTRO_NAME": "Ubuntu"})
	win := "/mnt/c/Users/r/.config/cali/cali.yaml"
	for _, win := range []string{win, "/mnt/d/Users/r/.config/cali/cali.yaml", "/c/Users/r/.config/cali/cali.yaml"} {
		dir, note := WSLConfig(env, "/h/.config/cali", fsOf(nil, win))
		if want := strings.TrimSuffix(win, "/cali.yaml"); dir != want || note != "" {
			t.Errorf("%s: got %s %q, want %s", win, dir, note, want)
		}
	}
}

func TestWSLConfigOwnManifestWins(t *testing.T) {
	env := envOf(map[string]string{"WSL_DISTRO_NAME": "Ubuntu"})
	fs := fsOf([]string{"/h/.config/cali/cali.yaml"}, "/mnt/c/Users/r/.config/cali/cali.yaml")
	if got, _ := WSLConfig(env, "/h/.config/cali", fs); got != "/h/.config/cali" {
		t.Errorf("Config = %s, want /h/.config/cali", got)
	}
}

func TestWSLConfigSeveralWindowsHomes(t *testing.T) {
	env := envOf(map[string]string{"WSL_DISTRO_NAME": "Ubuntu"})
	fs := fsOf(nil, "/mnt/c/Users/a/.config/cali/cali.yaml", "/mnt/c/Users/b/.config/cali/cali.yaml")
	dir, note := WSLConfig(env, "/h/.config/cali", fs)
	if dir != "/h/.config/cali" {
		t.Errorf("Config = %s, want /h/.config/cali", dir)
	}
	if !strings.Contains(note, "CALI_CONFIG_DIR") || !strings.Contains(note, "/mnt/c/Users/b/.config/cali") {
		t.Errorf("note = %q, want both homes and CALI_CONFIG_DIR", note)
	}
}

func TestWSLConfigOverridesSkipFallback(t *testing.T) {
	win := "/mnt/c/Users/r/.config/cali/cali.yaml"
	for k, want := range map[string]string{"CALI_CONFIG_DIR": "/o/c", "XDG_CONFIG_HOME": "/x/c/cali"} {
		v := strings.TrimSuffix(want, "/cali")
		env := envOf(map[string]string{"WSL_DISTRO_NAME": "Ubuntu", k: v})
		if got, _ := WSLConfig(env, want, fsOf(nil, win)); got != want {
			t.Errorf("%s: Config = %s, want %s", k, got, want)
		}
	}
}

func TestWSLConfigNotWSL(t *testing.T) {
	win := "/mnt/c/Users/r/.config/cali/cali.yaml"
	if got, _ := WSLConfig(envOf(nil), "/h/.config/cali", fsOf(nil, win)); got != "/h/.config/cali" {
		t.Errorf("Config = %s, want /h/.config/cali", got)
	}
}

func TestResolveWindowsLegacyAppData(t *testing.T) {
	env := envOf(map[string]string{"APPDATA": `C:\A`})
	fs := fsOf([]string{`C:\A\cali\cali.yaml`})
	if got := Resolve("windows", env, `C:\Users\r`, fs).Config; got != `C:\A\cali` {
		t.Errorf("Config = %s, want legacy %%APPDATA%%", got)
	}
	fs = fsOf([]string{`C:\A\cali\cali.yaml`, `C:\Users\r\.config\cali`})
	if got := Resolve("windows", env, `C:\Users\r`, fs).Config; got != `C:\Users\r\.config\cali` {
		t.Errorf("Config = %s, want home config once it exists", got)
	}
}

func TestResolveWindowsIgnoresXDG(t *testing.T) {
	env := envOf(map[string]string{"XDG_CONFIG_HOME": "/c/Users/r/.config"})
	if got := Resolve("windows", env, `C:\Users\r`, FS{}).Config; got != `C:\Users\r\.config\cali` {
		t.Errorf("Config = %s, want home config", got)
	}
}

// CALI-14 piece 1: WindowsHome picks the signed-in user's Windows profile, not
// whichever folder sits under Users. The listing is VDI-shaped: system folders,
// a file, other people's profiles and the signed-in user's.
func TestWindowsHome(t *testing.T) {
	dirsOnly := map[string]bool{}
	listing := []string{
		"/mnt/c/Users/Public", "/mnt/c/Users/Default", "/mnt/c/Users/Default User", "/mnt/c/Users/All Users",
		"/mnt/c/Users/desktop.ini", "/mnt/c/Users/alice", "/mnt/c/Users/bob", "/mnt/c/Users/Me",
	}
	for _, p := range listing {
		dirsOnly[p] = !strings.HasSuffix(p, ".ini")
	}
	fsWith := func(profile string, extra ...string) FS {
		for _, e := range extra {
			dirsOnly[e] = true
		}
		return FS{
			Glob: func(p string) ([]string, error) {
				if p == "/mnt/*/Users/*" {
					return listing, nil
				}
				return nil, nil
			},
			IsDir:   func(p string) bool { return dirsOnly[p] },
			Profile: func() string { return profile },
		}
	}
	wsl := map[string]string{"WSL_DISTRO_NAME": "Ubuntu", "USER": "me", "PATH": "/usr/bin"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range wsl {
			m[a] = b
		}
		m[k] = v
		return m
	}
	tests := []struct {
		name string
		env  map[string]string
		fs   FS
		want string
	}{
		{"override wins", with("CALI_WINDOWS_HOME", "/x"), fsWith("/mnt/c/Users/bob"), "/x"},
		{"Windows USERPROFILE", wsl, fsWith("/mnt/c/Users/bob"), "/mnt/c/Users/bob"},
		{"USERPROFILE not a folder falls through", wsl, fsWith("/mnt/c/Users/ghost"), "/mnt/c/Users/Me"},
		{"PATH names one Users folder", with("PATH", "/usr/bin:/mnt/c/Windows:/mnt/c/Users/alice/AppData/Local/bin:/mnt/c/Users/alice/go/bin"), fsWith(""), "/mnt/c/Users/alice"},
		{"PATH with two profiles falls to user name", with("PATH", "/mnt/c/Users/alice/bin:/mnt/c/Users/bob/bin"), fsWith(""), "/mnt/c/Users/Me"},
		{"user name, case-insensitive directory", wsl, fsWith(""), "/mnt/c/Users/Me"},
		{"one profile named unlike the user", with("USER", "roj"), FS{
			Glob: func(p string) ([]string, error) {
				if p == "/mnt/*/Users/*" {
					return []string{"/mnt/c/Users/Public", "/mnt/c/Users/RojCarranza"}, nil
				}
				return nil, nil
			},
			IsDir: func(string) bool { return true },
		}, "/mnt/c/Users/RojCarranza"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := WindowsHome(envOf(tt.env), tt.fs); err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}

	t.Run("a file named like the user does not count", func(t *testing.T) {
		fs := FS{Glob: func(string) ([]string, error) { return []string{"/mnt/c/Users/me"}, nil }, IsDir: func(string) bool { return false }}
		if got, err := WindowsHome(envOf(wsl), fs); err == nil {
			t.Errorf("got %q, want error", got)
		}
	})
	t.Run("unresolved lists folders only and names the override", func(t *testing.T) {
		_, err := WindowsHome(envOf(with("USER", "nobody")), fsWith(""))
		if err == nil {
			t.Fatal("want error")
		}
		for _, w := range []string{"CALI_WINDOWS_HOME", "/mnt/c/Users/alice", "/mnt/c/Users/bob"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error %q lacks %q", err, w)
			}
		}
		for _, w := range []string{"desktop.ini", "Public", "Default"} {
			if strings.Contains(err.Error(), w) {
				t.Errorf("error %q lists %q", err, w)
			}
		}
	})
	t.Run("no Users folder", func(t *testing.T) {
		if _, err := WindowsHome(envOf(wsl), FS{}); err == nil || !strings.Contains(err.Error(), "CALI_WINDOWS_HOME") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("outside WSL", func(t *testing.T) {
		if _, err := WindowsHome(envOf(nil), fsWith("/mnt/c/Users/bob")); err == nil {
			t.Error("want error")
		}
	})
}
