package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rojcarranza/cali/internal/skillfs"
)

const (
	treeOld = "1111111111111111111111111111111111111111"
	treeNew = "2222222222222222222222222222222222222222"
)

func baseTree(body string) skillfs.Tree {
	return skillfs.Tree{{Path: "SKILL.md", Data: []byte("---\nname: x\ndescription: D.\n---\n" + body)}}
}

// An unedited folder of an older version is matched against the other stored
// copies: it is behind, with no edits (CALI-19, machine 1).
func TestFolderBaseMatchesOlderStoredCopy(t *testing.T) {
	data := t.TempDir()
	for tr, body := range map[string]string{treeOld: "v1\n", treeNew: "v2\n"} {
		if err := Put(data, tr, baseTree(body)); err != nil {
			t.Fatal(err)
		}
	}
	b, err := FolderBase(data, "/p/x", baseTree("v1\n"), treeNew)
	if err != nil {
		t.Fatal(err)
	}
	if b.Tree != treeOld || b.Edited {
		t.Fatalf("base = %s edited=%v, want %s unedited", b.Tree, b.Edited, treeOld)
	}
	b, _ = FolderBase(data, "/p/x", baseTree("v2\n"), treeNew)
	if b.Tree != treeNew || b.Edited {
		t.Fatalf("current folder: base = %s edited=%v", b.Tree, b.Edited)
	}
}

// An edited folder takes the version recorded when Cali wrote it, not the lock's.
func TestFolderBaseUsesRecordForEditedFolder(t *testing.T) {
	data := t.TempDir()
	for tr, body := range map[string]string{treeOld: "v1\n", treeNew: "v2\n"} {
		if err := Put(data, tr, baseTree(body)); err != nil {
			t.Fatal(err)
		}
	}
	edited := baseTree("v1 plus my edit\n")
	b, _ := FolderBase(data, "/p/x", edited, treeNew)
	if b.Tree != treeNew || !b.Edited {
		t.Fatalf("without a record the lock is the base: %s edited=%v", b.Tree, b.Edited)
	}
	if err := SetBase(data, "/p/x", treeOld); err != nil {
		t.Fatal(err)
	}
	b, _ = FolderBase(data, "/p/x", edited, treeNew)
	if b.Tree != treeOld || !b.Edited {
		t.Fatalf("with a record: base = %s edited=%v, want %s edited", b.Tree, b.Edited, treeOld)
	}
	if err := DelBase(data, "/p/x"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := GetBase(data, "/p/x"); ok {
		t.Fatal("record not deleted")
	}
}

// A folder Cali wrote from the locked tree and that now holds an older stored
// copy was changed by the user (say, restored from a backup): edited, not behind.
func TestFolderBaseRecordOfLockedTreeMeansEdited(t *testing.T) {
	data := t.TempDir()
	for tr, body := range map[string]string{treeOld: "v1\n", treeNew: "v2\n"} {
		if err := Put(data, tr, baseTree(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetBase(data, "/p/x", treeNew); err != nil {
		t.Fatal(err)
	}
	b, err := FolderBase(data, "/p/x", baseTree("v1\n"), treeNew)
	if err != nil {
		t.Fatal(err)
	}
	if b.Tree != treeNew || !b.Edited {
		t.Fatalf("base = %s edited=%v, want %s edited", b.Tree, b.Edited, treeNew)
	}
}

// A damaged tree in bases.json is no record: the folder is still matched.
func TestFolderBaseIgnoresDamagedRecord(t *testing.T) {
	data := t.TempDir()
	for tr, body := range map[string]string{treeOld: "v1\n", treeNew: "v2\n"} {
		if err := Put(data, tr, baseTree(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(data, "bases.json"), []byte(`{"version":1,"folders":{"/p/x":"../nope"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := FolderBase(data, "/p/x", baseTree("v1\n"), treeNew)
	if err != nil {
		t.Fatal(err)
	}
	if b.Tree != treeOld || b.Edited {
		t.Fatalf("base = %s edited=%v, want %s unedited", b.Tree, b.Edited, treeOld)
	}
}
