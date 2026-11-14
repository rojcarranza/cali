package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rojcarranza/cali/internal/skillfs"
)

// basesFile is the per-machine record of the tree each skill folder was last
// written from (ADR 0014). It lives in <data>, never in cali.lock, because
// two homes on one machine, or two machines, hold folders of different versions.
const basesFile = "bases.json"

type bases struct {
	Version int               `json:"version"`
	Folders map[string]string `json:"folders"` // absolute folder path -> tree SHA
}

func readBases(dataDir string) (bases, error) {
	b := bases{Version: 1, Folders: map[string]string{}}
	data, err := os.ReadFile(filepath.Join(dataDir, basesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if err := json.Unmarshal(data, &b); err != nil || b.Version != 1 {
		// A damaged record only loses the optimisation: folders fall back to
		// being matched against the stored copies.
		return bases{Version: 1, Folders: map[string]string{}}, nil
	}
	if b.Folders == nil {
		b.Folders = map[string]string{}
	}
	for f, t := range b.Folders {
		if checkTree(t) != nil {
			delete(b.Folders, f)
		}
	}
	return b, nil
}

func writeBases(dataDir string, b bases) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".bases-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, filepath.Join(dataDir, basesFile)); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// SetBase records that folder now holds the pristine copy of tree, or an edit of it.
func SetBase(dataDir, folder, tree string) error {
	if err := checkTree(tree); err != nil {
		return err
	}
	b, err := readBases(dataDir)
	if err != nil {
		return err
	}
	if b.Folders[folder] == tree {
		return nil
	}
	b.Folders[folder] = tree
	return writeBases(dataDir, b)
}

// GetBase returns the tree recorded for folder.
func GetBase(dataDir, folder string) (string, bool, error) {
	b, err := readBases(dataDir)
	if err != nil {
		return "", false, err
	}
	t, ok := b.Folders[folder]
	return t, ok, nil
}

// DelBase forgets the record for folder, once Cali removed it.
func DelBase(dataDir, folder string) error {
	b, err := readBases(dataDir)
	if err != nil {
		return err
	}
	if _, ok := b.Folders[folder]; !ok {
		return nil
	}
	delete(b.Folders, folder)
	return writeBases(dataDir, b)
}

// FindEqual returns the tree of a stored pristine copy equal to t.
func FindEqual(dataDir string, t skillfs.Tree) (string, bool, error) {
	ents, err := os.ReadDir(filepath.Join(dataDir, "pristine"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, e := range ents {
		if !e.IsDir() || checkTree(e.Name()) != nil {
			continue
		}
		have, ok, err := Get(dataDir, e.Name())
		if err != nil || !ok {
			continue // one unreadable copy must not hide the others
		}
		if skillfs.Equal(have, t) {
			return e.Name(), true, nil
		}
	}
	return "", false, nil
}

// Base is the version an installed folder was written from.
type Base struct {
	Tree   string       // tree SHA of Files
	Files  skillfs.Tree // the pristine copy; nil when no stored copy is known
	Edited bool         // the folder differs from Files
}

// FolderBase works out which stored version the folder at folder (holding
// have) was written from, given the tree the lock now pins. In order:
// the folder equals the locked copy; the record of what Cali wrote there
// (ADR 0014); another stored copy it equals (no edits, behind the lock);
// otherwise the locked copy, edited. Files is nil when the locked copy is lost
// and nothing else matches.
func FolderBase(dataDir, folder string, have skillfs.Tree, lockTree string) (Base, error) {
	locked, haveLocked, err := Get(dataDir, lockTree)
	if err != nil {
		return Base{}, err
	}
	if haveLocked && skillfs.Equal(have, locked) {
		return Base{Tree: lockTree, Files: locked}, nil
	}
	if rec, ok, err := GetBase(dataDir, folder); err != nil {
		return Base{}, err
	} else if ok {
		if t, ok, err := Get(dataDir, rec); err != nil {
			return Base{}, err
		} else if ok {
			return Base{Tree: rec, Files: t, Edited: !skillfs.Equal(have, t)}, nil
		}
	}
	if tree, ok, err := FindEqual(dataDir, have); err != nil {
		return Base{}, err
	} else if ok {
		t, _, err := Get(dataDir, tree)
		if err != nil {
			return Base{}, fmt.Errorf("pristine copy %s: %w", tree, err)
		}
		return Base{Tree: tree, Files: t}, nil
	}
	return Base{Tree: lockTree, Files: locked, Edited: true}, nil
}
