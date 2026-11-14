package skillstate

import (
	"errors"
	"os"

	"github.com/rojcarranza/cali/internal/render"
	"github.com/rojcarranza/cali/internal/skillfs"
	"github.com/rojcarranza/cali/internal/store"
)

// Folder is what Inspect read about one skill folder.
type Folder struct {
	Fact     FolderFact
	Tree     skillfs.Tree // the folder's files; nil unless it is a readable folder
	Odd      string       // why a present path is not a folder Cali manages
	Pristine bool         // the stored copy of lockTree exists
}

// Inspect reads the folder at dir and compares it with the stored copy of
// lockTree. Pass lockTree "" when nothing is locked: a folder that is there
// is then FolderPresent. A symlink, a file or an unreadable folder is
// FolderEdited with Odd set, so no command ever replaces it.
func Inspect(dataDir, dir, lockTree string) (Folder, error) {
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return Folder{Fact: FolderNone}, nil
	}
	if err != nil {
		return Folder{}, err
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return Folder{Fact: FolderEdited, Odd: "symlink, not managed by Cali"}, nil
	case !fi.IsDir():
		return Folder{Fact: FolderEdited, Odd: "not a directory"}, nil
	}
	have, err := skillfs.ReadDir(dir)
	if err != nil {
		// One unreadable folder (say a symlink inside it) must not hide every other row.
		return Folder{Fact: FolderEdited, Odd: render.Sanitize(err.Error())}, nil
	}
	f := Folder{Fact: FolderPresent, Tree: have}
	if lockTree == "" {
		return f, nil
	}
	pristine, ok, err := store.Get(dataDir, lockTree)
	if err != nil {
		return Folder{}, err
	}
	if !ok {
		return f, nil
	}
	f.Pristine = true
	if skillfs.Equal(have, pristine) {
		f.Fact = FolderSame
		return f, nil
	}
	b, err := store.FolderBase(dataDir, dir, have, lockTree)
	if err != nil {
		return Folder{}, err
	}
	f.Fact = FolderEdited
	if !b.Edited {
		f.Fact = FolderBehind
	}
	return f, nil
}
