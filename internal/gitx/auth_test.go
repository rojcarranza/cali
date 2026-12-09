package gitx

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/source"
)

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		m[k] = v
	}
	return m
}

func TestAuthEnvOnlyGithub(t *testing.T) {
	getenv := func(k string) string {
		if k == "GITHUB_TOKEN" {
			return "tok123"
		}
		return ""
	}
	got := envMap(AuthEnv("github.com", getenv, nil))
	if got["GIT_CONFIG_COUNT"] != "1" ||
		got["GIT_CONFIG_KEY_0"] != "http.https://github.com/.extraheader" {
		t.Fatalf("env = %v", got)
	}
	want := "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:tok123"))
	if got["GIT_CONFIG_VALUE_0"] != want {
		t.Fatalf("value = %q", got["GIT_CONFIG_VALUE_0"])
	}
	for _, e := range AuthEnv("github.com", getenv, nil) {
		if strings.Contains(e, "tok123") {
			t.Fatalf("raw token in %q", e)
		}
	}
	if env := AuthEnv("example.com", getenv, nil); len(env) != 0 {
		t.Fatalf("non-github env = %v", env)
	}
}

func TestScrubRemovesCredentials(t *testing.T) {
	env := AuthEnv("github.com", func(string) string { return "s3cr3t-token" }, nil)
	cred := strings.TrimPrefix(envMap(env)["GIT_CONFIG_VALUE_0"], "AUTHORIZATION: basic ")
	in := "fatal: header AUTHORIZATION: basic " + cred + " and s3cr3t-token seen"
	out := scrub(in, env)
	if strings.Contains(out, "s3cr3t-token") || strings.Contains(out, cred) {
		t.Fatalf("scrub left credentials: %q", out)
	}
}

func TestAuthEnvTokenOrder(t *testing.T) {
	val := func(env []string) string { return envMap(env)["GIT_CONFIG_VALUE_0"] }
	enc := func(tok string) string {
		return "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+tok))
	}
	both := func(k string) string {
		return map[string]string{"GITHUB_TOKEN": "a", "GH_TOKEN": "b"}[k]
	}
	if got := val(AuthEnv("github.com", both, nil)); got != enc("a") {
		t.Errorf("GITHUB_TOKEN should win, got %q", got)
	}
	gh := func(k string) string { return map[string]string{"GH_TOKEN": "b"}[k] }
	if got := val(AuthEnv("github.com", gh, nil)); got != enc("b") {
		t.Errorf("GH_TOKEN, got %q", got)
	}
	none := func(string) string { return "" }
	if got := val(AuthEnv("github.com", none, func() (string, error) { return "c\n", nil })); got != enc("c") {
		t.Errorf("gh fallback, got %q", got)
	}
	if env := AuthEnv("github.com", none, func() (string, error) { return "", errors.New("no gh") }); len(env) != 0 {
		t.Errorf("env = %v", env)
	}
	if env := AuthEnv("github.com", none, nil); len(env) != 0 {
		t.Errorf("env = %v", env)
	}
}

// gitHTTPS serves the repository src read-only over HTTPS through git
// http-backend and returns its URL. A request that carries an Authorization
// header gets what github.com answers a token it does not accept: 401 with a
// Basic challenge. A request without one is served, as for a public repo.
func gitHTTPS(t *testing.T, src string) string {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "owner", "repo")
	git(t, root, "clone", "-q", "--bare", src, bare)
	git(t, bare, "config", "uploadpack.allowFilter", "true")
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{
		Path:       gitPath,
		Args:       []string{"http-backend"},
		Env:        []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
		InheritEnv: []string{"PATH", "HOME", "GIT_CONFIG_GLOBAL", "SYSTEMROOT"},
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			http.Error(w, "Invalid username or token.", http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	// No askpass program may answer git's login prompt, as on a computer
	// without one: the prompt then fails the fetch.
	t.Setenv("GIT_ASKPASS", "")
	t.Setenv("SSH_ASKPASS", "")
	return srv.URL + "/owner/repo"
}

// Issue #102: cali setup failed to fetch a public GitHub repo on a computer
// whose token GitHub rejects (gh's token for a GHE.com host, or an expired
// one), with "could not read Username ... terminal prompts disabled".
func TestFetchRetriesWithoutATokenTheServerRejects(t *testing.T) {
	url := gitHTTPS(t, fixture(t))
	r, err := Open(t.TempDir(), source.Spec{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "/")
	if err := r.Fetch(context.Background(), headerEnv("https://"+host+"/", "expired-token")); err != nil {
		t.Fatalf("fetch of a public repo with a rejected token: %v", err)
	}
	c, err := r.Resolve("main")
	if err != nil {
		t.Fatal(err)
	}
	// The blob-less mirror downloads the files now, without the token too.
	tree, err := exportAt(r, c, "skills/a")
	if err != nil {
		t.Fatalf("export after the fetch: %v", err)
	}
	if len(tree) == 0 || tree[0].Path != "SKILL.md" || string(tree[0].Data) != "---\nname: a\n---\r\nline\r\n" {
		t.Fatalf("tree = %+v", tree)
	}
}
