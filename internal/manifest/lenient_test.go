package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rojcarranza/cali/internal/source"
)

// ADR 0013: a skills repo's cali.yaml may come from a newer cali.
func TestParseLenientSkipsWhatItDoesNotKnow(t *testing.T) {
	data := "version: 2\nfuture: x\ntargets: [claude, vim]\nsources: [github:a/b, 'ftp://x']\nskills:\n" +
		"  good:\n    source: github:a/b//skills/good\n    colour: red\n" +
		"  bad:\n    source: nonsense\n" +
		"  Bad_Name:\n    source: github:a/b\n"
	m, warns, err := ParseLenient([]byte(data), source.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Skills) != 1 || m.Skills["good"].Source != "github:a/b//skills/good" {
		t.Fatalf("skills %+v", m.Skills)
	}
	if len(m.Targets) != 1 || len(m.Sources) != 1 {
		t.Fatalf("targets %v sources %v", m.Targets, m.Sources)
	}
	all := strings.Join(warns, "\n")
	for _, w := range []string{"future", "colour", "version 2", "bad", "Bad_Name", "ftp"} {
		if !strings.Contains(all, w) {
			t.Errorf("no warning mentions %q:\n%s", w, all)
		}
	}
	if _, _, err := ParseLenient([]byte("- a\n- b\n"), source.Options{}); err == nil {
		t.Error("a list is not a manifest")
	}
}

// The user's own cali.yaml stays strict, but names the field.
func TestReadUnknownFieldNamesIt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cali.yaml")
	if err := os.WriteFile(p, []byte("version: 1\nflavour: mint\nskills: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Read(p)
	var uf *UnknownFieldError
	if !errors.As(err, &uf) || len(uf.Fields) != 1 || !strings.Contains(uf.Fields[0], "flavour") {
		t.Fatalf("got %v", err)
	}
}
