// Package dirs resolves Cali's per-user config, data and cache directories
// (ADR 0005, ADR 0009).
package dirs

import (
	"errors"
	"strings"
)

// Dirs holds the resolved per-user directories and the home directory.
type Dirs struct {
	Config, Data, Cache, Home string
}

// FS is what Resolve asks the file system. A nil func means nothing exists
// and nothing matches.
type FS struct {
	Exists func(path string) bool
	Glob   func(pattern string) ([]string, error)
	// IsDir reports whether path is a directory.
	IsDir func(path string) bool
	// Profile returns the signed-in Windows user's home as a WSL path, from
	// Windows' %USERPROFILE%, or "" when Windows cannot be asked.
	Profile func() string
}

// wslConfigGlobs find global manifests in Windows homes from WSL, so cali in
// WSL and cali.exe in Git Bash share one (ADR 0009): any drive under the
// default /mnt automount root, or under root = / in /etc/wsl.conf.
// shortcut: other automount roots are not searched; CALI_CONFIG_DIR covers them.
var wslConfigGlobs = []string{"/mnt/*/Users/*/.config/cali/cali.yaml", "/*/Users/*/.config/cali/cali.yaml"}

// Resolve computes the directories for goos. env is typically os.Getenv and
// home os.UserHomeDir(). Paths are joined with explicit separators (never the
// host's filepath) so results are the same on any host. Empty environment
// values count as unset.
func Resolve(goos string, env func(string) string, home string, fs FS) Dirs {
	if goos == "windows" {
		return resolveWindows(env, home, fs)
	}
	return Dirs{
		Config: pick(env, "CALI_CONFIG_DIR", "XDG_CONFIG_HOME", home, ".config", "/"),
		Data:   pick(env, "CALI_DATA_DIR", "XDG_DATA_HOME", home, ".local/share", "/"),
		Cache:  pick(env, "CALI_CACHE_DIR", "XDG_CACHE_HOME", home, ".cache", "/"),
		Home:   home,
	}
}

// WSLConfig applies ADR 0009's WSL fallback to config, the dir Resolve chose.
// In WSL with neither CALI_CONFIG_DIR nor XDG_CONFIG_HOME set and no
// config/cali.yaml, it returns the one Windows home's config dir that holds a
// cali.yaml. With several, it keeps config and note says why. It globs the
// Windows drive, so callers run it only when the global scope is used.
func WSLConfig(env func(string) string, config string, fs FS) (dir, note string) {
	if env == nil || env("WSL_DISTRO_NAME") == "" || env("CALI_CONFIG_DIR") != "" || env("XDG_CONFIG_HOME") != "" ||
		fs.exists(config+"/cali.yaml") {
		return config, ""
	}
	var m []string
	for _, g := range wslConfigGlobs {
		m = append(m, fs.glob(g)...)
	}
	switch len(m) {
	case 0:
		return config, ""
	case 1:
		return strings.TrimSuffix(m[0], "/cali.yaml"), ""
	}
	return config, "several Windows homes hold a global cali.yaml (" + strings.Join(m, ", ") +
		"); set CALI_CONFIG_DIR to the one to use"
}

// windowsHomeGlobs find Windows profile folders from WSL (ADR 0010), under the
// same automount roots as wslConfigGlobs.
var windowsHomeGlobs = []string{"/mnt/*/Users/*", "/*/Users/*"}

// windowsSystemProfiles are folders under Users that are not a person's home.
var windowsSystemProfiles = map[string]bool{"public": true, "default": true, "default user": true, "all users": true}

// WindowsHome returns the Windows home that global installs target from WSL
// (ADR 0010), the first of: $CALI_WINDOWS_HOME; Windows' %USERPROFILE% (FS.Profile,
// via cmd.exe interop); the one Users folder named in PATH; the one directory
// under the Users folders named like the signed-in user ($USER, else $LOGNAME); the only directory
// under the Users folders. Only directories count, never files such as desktop.ini. When none decides, it returns an
// error listing the folders found and naming CALI_WINDOWS_HOME.
func WindowsHome(env func(string) string, fs FS) (string, error) {
	if v := env("CALI_WINDOWS_HOME"); v != "" {
		return v, nil
	}
	if env("WSL_DISTRO_NAME") == "" {
		return "", errors.New("--windows-home works only in WSL; set CALI_WINDOWS_HOME to use another folder")
	}
	if fs.Profile != nil {
		if p := fs.Profile(); p != "" && fs.isDir(p) {
			return p, nil
		}
	}
	if m := pathProfiles(env("PATH"), fs); len(m) == 1 {
		return m[0], nil
	}
	var all, named []string
	user := strings.ToLower(env("USER"))
	if user == "" {
		user = strings.ToLower(env("LOGNAME"))
	}
	for _, g := range windowsHomeGlobs {
		for _, p := range fs.glob(g) {
			name := strings.ToLower(p[strings.LastIndex(p, "/")+1:])
			if windowsSystemProfiles[name] || !fs.isDir(p) {
				continue
			}
			all = append(all, p)
			if user != "" && name == user {
				named = append(named, p)
			}
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	if len(all) == 1 {
		return all[0], nil
	}
	if len(all) == 0 {
		return "", errors.New("no Windows home found under /mnt/*/Users; set CALI_WINDOWS_HOME to it")
	}
	return "", errors.New("could not tell which Windows home is yours among " + strings.Join(all, ", ") +
		"; set CALI_WINDOWS_HOME to the one to use")
}

// pathProfiles returns the distinct profile folders (X/Users/NAME) that PATH
// entries point into, WSL appends the Windows PATH, which holds the signed-in user's own folders.
func pathProfiles(path string, fs FS) []string {
	var m []string
	seen := map[string]bool{}
	for _, e := range strings.Split(path, ":") {
		parts := strings.Split(e, "/")
		for i := 1; i+1 < len(parts); i++ {
			if parts[i] != "Users" || (i != 2 && i != 3) {
				continue
			}
			// /mnt/c/Users/NAME/... (i=3) or /c/Users/NAME/... (i=2)
			home := strings.Join(parts[:i+2], "/")
			if windowsSystemProfiles[strings.ToLower(parts[i+1])] || seen[home] || !fs.isDir(home) {
				break
			}
			seen[home] = true
			m = append(m, home)
			break
		}
	}
	return m
}

func (fs FS) isDir(p string) bool { return fs.IsDir != nil && fs.IsDir(p) }

func (fs FS) exists(p string) bool { return fs.Exists != nil && fs.Exists(p) }

func (fs FS) glob(pattern string) []string {
	if fs.Glob == nil {
		return nil
	}
	m, _ := fs.Glob(pattern) // the patterns are constant, so ErrBadPattern cannot happen
	return m
}

func pick(env func(string) string, caliVar, xdgVar, home, rel, sep string) string {
	if v := env(caliVar); v != "" {
		return v
	}
	if v := env(xdgVar); v != "" {
		return join(sep, v, "cali")
	}
	return join(sep, home, rel, "cali")
}

func resolveWindows(env func(string) string, home string, fs FS) Dirs {
	roaming := env("APPDATA")
	if roaming == "" {
		roaming = join(`\`, home, "AppData", "Roaming")
	}
	local := env("LOCALAPPDATA")
	if local == "" {
		local = join(`\`, home, "AppData", "Local")
	}
	d := Dirs{
		Config: join(`\`, home, ".config", "cali"),
		Data:   join(`\`, local, "cali", "data"),
		Cache:  join(`\`, local, "cali", "cache"),
		Home:   home,
	}
	// A global manifest from before ADR 0009 keeps working until the new dir exists.
	if legacy := join(`\`, roaming, "cali"); !fs.exists(d.Config) && fs.exists(legacy+`\cali.yaml`) {
		d.Config = legacy
	}
	if v := env("CALI_CONFIG_DIR"); v != "" {
		d.Config = v
	}
	if v := env("CALI_DATA_DIR"); v != "" {
		d.Data = v
	}
	if v := env("CALI_CACHE_DIR"); v != "" {
		d.Cache = v
	}
	return d
}

func join(sep string, parts ...string) string {
	return strings.Join(parts, sep)
}
