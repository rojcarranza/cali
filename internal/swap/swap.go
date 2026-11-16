// Package swap replaces a skill folder through named steps, undoes it from
// any step, and records the step so a later run can finish or undo a swap
// that was stopped (ADR 0016).
//
// The steps run in order: Stage writes the new tree beside the folder, Aside
// moves the old folder to a reserved .cali-old-* name and checks its bytes,
// Place renames the staged tree into the folder's name, Finish removes the old
// folder. A caller may skip steps (add has no old folder, remove has no new
// tree) and may call Undo after any of them.
package swap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rojcarranza/cali/internal/skillfs"
)

// Step names how far a swap got.
type Step string

// The steps of a swap. Commit is not a step of one folder: update fires it
// once, after every folder is placed and before the lock is written.
const (
	StepStage  Step = "stage"
	StepAside  Step = "aside"
	StepPlace  Step = "place"
	StepCommit Step = "commit"
	StepFinish Step = "finish"
)

// What a swap leaves behind, by name.
const (
	StagingPrefix = ".cali-staging-"
	OldPrefix     = ".cali-old-"
)

// Errors a caller tells apart.
var (
	// ErrChanged: the old folder is not the bytes the caller checked. It was put back.
	ErrChanged = errors.New("folder changed")
	// ErrAppeared: something is at the folder's name where none may be.
	ErrAppeared = errors.New("folder appeared")
	// ErrCrash is what a test hook returns to stop a swap where it stands, as a
	// killed process would: nothing is undone and the record stays.
	ErrCrash = errors.New("swap stopped by test")
)

// Hook, when set by a test, runs just before each step; s is nil for Commit.
// A non-nil error stops the step and is returned by it.
var Hook func(step Step, s *Swap) error

func fire(step Step, s *Swap) error {
	if Hook == nil {
		return nil
	}
	return Hook(step, s)
}

// Reach fires the Commit step for a caller that writes its record after placing folders.
func Reach() error { return fire(StepCommit, nil) }

// Swap is one folder being replaced. The zero value of Rename means os.Rename;
// an empty Data keeps no record.
type Swap struct {
	Name   string // skill name, kept in the record and used for backups
	Final  string // the folder
	Data   string // cali data dir for the record
	Rename func(oldpath, newpath string) error

	staging, old string
	expect       skillfs.Tree
	step         Step
	placed       bool
}

// Old is where the previous folder waits, empty when none was moved aside.
func (s *Swap) Old() string { return s.old }

func (s *Swap) rename(a, b string) error {
	if s.Rename != nil {
		return s.Rename(a, b)
	}
	return os.Rename(a, b)
}

// Stage writes t to a fresh .cali-staging-* folder beside Final. On error
// nothing is left behind.
func (s *Swap) Stage(t skillfs.Tree) error {
	if err := fire(StepStage, s); err != nil {
		return err
	}
	parent := filepath.Dir(s.Final)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, StagingPrefix+"*")
	if err != nil {
		return err
	}
	// MkdirTemp creates 0700; the installed folder must be readable like any other.
	if err := os.Chmod(staging, 0o755); err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	if err := t.WriteTo(staging); err != nil {
		_ = os.RemoveAll(staging)
		return fmt.Errorf("write %s: %w", staging, err)
	}
	s.staging = staging
	s.step = StepStage
	s.save()
	return nil
}

// Aside moves Final to a reserved .cali-old-* name and checks that it holds
// exactly expect. When it does not, the folder is moved back and Aside returns
// ErrChanged; when it cannot be moved back the error names where it is.
func (s *Swap) Aside(expect skillfs.Tree) error {
	if err := fire(StepAside, s); err != nil {
		return err
	}
	old, err := os.MkdirTemp(filepath.Dir(s.Final), OldPrefix+"*")
	if err == nil {
		err = os.Remove(old) // reserve a unique name, then free it for the rename
	}
	if err == nil {
		err = s.rename(s.Final, old)
	}
	if err != nil {
		return fmt.Errorf("move %s aside: %w", s.Final, err)
	}
	s.old, s.expect, s.step = old, expect, StepAside
	s.save()
	if !s.Unchanged() {
		if rerr := s.rename(old, s.Final); rerr != nil {
			return fmt.Errorf("%s changed and could not be moved back; it is at %s: %w", s.Final, old, rerr)
		}
		s.drop()
		s.old = ""
		return fmt.Errorf("%s: %w", s.Final, ErrChanged)
	}
	return nil
}

// Unchanged reports whether the old folder still holds exactly what Aside
// checked, so a caller moving several folders can check all before removing one.
func (s *Swap) Unchanged() bool {
	cur, err := skillfs.ReadDir(s.old)
	return err == nil && skillfs.SameBytes(cur, s.expect)
}

// Place renames the staged tree to Final. Final must not exist.
func (s *Swap) Place() error {
	if err := fire(StepPlace, s); err != nil {
		return err
	}
	if _, err := os.Lstat(s.Final); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("%s: %w", s.Final, ErrAppeared)
	}
	if err := s.rename(s.staging, s.Final); err != nil {
		return fmt.Errorf("move %s into place: %w", s.Final, err)
	}
	s.placed = true
	s.step = StepPlace
	if s.old == "" {
		s.drop() // nothing is left to finish
	} else {
		s.save()
	}
	return nil
}

// Finish removes the old folder, unless it changed after Aside: then it stays
// and kept is true. An error leaves it where it is.
func (s *Swap) Finish() (kept bool, err error) {
	if s.old == "" {
		s.drop()
		return false, nil
	}
	if err := fire(StepFinish, s); err != nil {
		return false, err
	}
	if !s.Unchanged() {
		// Settled: the folder stays as a leftover that doctor lists and nothing deletes.
		s.drop()
		return true, nil
	}
	if err := os.RemoveAll(s.old); err != nil {
		// A folder part-deleted must not be restored by a later run: leave it as a leftover doctor lists.
		s.drop()
		return false, fmt.Errorf("remove %s (moved to %s): %w", s.Final, s.old, err)
	}
	s.drop()
	s.old = ""
	return false, nil
}

// Remove finishes the swap as Finish does. When the old folder changed after
// Aside it is put back and kept is true; err is then only a failure to put it
// back, which names where the folder is.
func (s *Swap) Remove() (kept bool, err error) {
	kept, err = s.Finish()
	if !kept {
		return false, err
	}
	return true, s.Undo()
}

// Undo puts the folder back as it was before the swap, from whatever step it
// reached: the staged tree and a placed tree are removed, the old folder is
// moved back. It never touches a folder it did not move.
func (s *Swap) Undo() error {
	var errs []error
	if s.staging != "" {
		if err := os.RemoveAll(s.staging); err != nil {
			errs = append(errs, err)
		}
	}
	if s.placed {
		if err := os.RemoveAll(s.Final); err != nil {
			errs = append(errs, fmt.Errorf("remove %s failed, so the previous folder cannot go back: %w", s.Final, err))
			if s.old != "" {
				errs = append(errs, fmt.Errorf("the previous folder is at %s", s.old))
			}
			return errors.Join(errs...)
		}
	}
	if s.old != "" {
		if err := s.rename(s.old, s.Final); err != nil {
			errs = append(errs, fmt.Errorf("restore %s failed, the previous folder is at %s: %w", s.Final, s.old, err))
			return errors.Join(errs...)
		}
	}
	if len(errs) == 0 {
		s.drop()
	}
	s.staging, s.old, s.placed = "", "", false
	return errors.Join(errs...)
}
