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
	// Pristine says whether the stored copy exists, for odd folders too, so
	// every command names them modified rather than base-lost.
	var pristine skillfs.Tree
	havePristine := false
	if lockTree != "" {
		if pristine, havePristine, err = store.Get(dataDir, lockTree); err != nil {
			return Folder{}, err
		}
	}
	var have skillfs.Tree
	odd := ""
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		odd = "symlink, not managed by Cali"
	case !fi.IsDir():
		odd = "not a directory"
	default:
		if have, err = skillfs.ReadDir(dir); err != nil {
			// One unreadable folder (say a symlink inside it) must not hide every other row.
			odd = render.Sanitize(err.Error())
		}
	}
	if odd != "" {
		return Folder{Fact: FolderEdited, Odd: odd, Pristine: havePristine}, nil
	}
	f := Folder{Fact: FolderPresent, Tree: have, Pristine: havePristine}
	if !havePristine {
		return f, nil
	}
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
