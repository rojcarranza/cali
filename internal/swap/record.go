package swap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rojcarranza/cali/internal/backup"
	"github.com/rojcarranza/cali/internal/skillfs"
)

// recordDir holds one JSON file per swap in progress, in the data dir. It is
// per machine, like bases.json (ADR 0014).
const recordDir = "swaps"

// Pending is a swap a run did not finish, as the record says.
type Pending struct {
	Name    string `json:"name"`
	Final   string `json:"final"`
	Staging string `json:"staging,omitempty"`
	Old     string `json:"old,omitempty"`
	Step    Step   `json:"step"`
	file    string
}

func (s *Swap) id() string {
	switch {
	case s.staging != "":
		return filepath.Base(s.staging)
	case s.old != "":
		return filepath.Base(s.old)
	}
	return ""
}

// save writes the record for the step the swap reached. A record that cannot
// be written never stops a folder change: the next run then finds only the
// leftover folders, which doctor still lists.
func (s *Swap) save() {
	if s.Data == "" || s.id() == "" {
		return
	}
	data, err := json.Marshal(Pending{Name: s.Name, Final: s.Final, Staging: s.staging, Old: s.old, Step: s.step})
	if err != nil {
		return
	}
	dir := filepath.Join(s.Data, recordDir)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".rec-*.tmp")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if errors.Join(werr, cerr) != nil || os.Rename(tmp.Name(), filepath.Join(dir, s.id()+".json")) != nil {
		_ = os.Remove(tmp.Name())
	}
}

func (s *Swap) drop() {
	if s.Data != "" && s.id() != "" {
		_ = os.Remove(filepath.Join(s.Data, recordDir, s.id()+".json"))
	}
}

// List returns the swaps whose records remain, sorted by folder.
func List(dataDir string) []Pending {
	ents, _ := os.ReadDir(filepath.Join(dataDir, recordDir))
	var ps []Pending
	for _, e := range ents {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		file := filepath.Join(dataDir, recordDir, e.Name())
		data, err := os.ReadFile(file)
		var p Pending
		if err != nil || json.Unmarshal(data, &p) != nil || p.Final == "" {
			continue // damaged: the leftover folders are still listed by name
		}
		p.file = file
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Final < ps[j].Final })
	return ps
}

// Recover finishes or undoes every recorded swap and reports each on out:
//   - stage: the staged tree is removed, the folder was never touched.
//   - aside: the old folder is moved back, when nothing is at its name.
//   - place: the new folder is in; the old one is backed up, then removed.
//   - finish: the old folder was being removed; the rest of it is removed.
//
// A swap it cannot settle is left as it is and named. rename is os.Rename
// when nil.
func Recover(dataDir string, rename func(string, string) error, out io.Writer) {
	if out == nil {
		out = io.Discard
	}
	for _, p := range List(dataDir) {
		say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
		done := func() { _ = os.Remove(p.file) }
		switch p.Step {
		case StepStage:
			if err := os.RemoveAll(p.Staging); err != nil {
				say("warning: could not remove %s left by an interrupted swap: %v", p.Staging, err)
				continue
			}
			say("removed %s left by an interrupted swap; the skill folder was not changed", p.Staging)
			done()
		case StepAside:
			if _, err := os.Lstat(p.Old); err != nil {
				done() // already moved back or gone
				continue
			}
			if _, err := os.Lstat(p.Final); !errors.Is(err, os.ErrNotExist) {
				say("warning: %s was moved aside by an interrupted swap and %s exists again; compare them and delete one", p.Old, p.Final)
				continue
			}
			mv := rename
			if mv == nil {
				mv = os.Rename
			}
			if err := mv(p.Old, p.Final); err != nil {
				say("warning: could not move %s back to %s: %v", p.Old, p.Final, err)
				continue
			}
			_ = os.RemoveAll(p.Staging)
			say("restored %s: an interrupted swap had moved it aside", p.Final)
			done()
		case StepPlace:
			t, err := skillfs.ReadDir(p.Old)
			if err != nil {
				done() // old folder is gone: nothing to finish
				continue
			}
			dir, err := backup.Save(dataDir, p.Name, t, nil)
			if err != nil {
				say("warning: could not back up %s from an interrupted swap: %v", p.Old, err)
				continue
			}
			if err := os.RemoveAll(p.Old); err != nil {
				say("warning: could not remove %s: %v", p.Old, err)
				continue
			}
			say("finished an interrupted swap of %s; the previous folder is backed up at %s", p.Final, dir)
			done()
		case StepFinish:
			if err := os.RemoveAll(p.Old); err != nil {
				say("warning: could not remove %s: %v", p.Old, err)
				continue
			}
			done()
		default:
			done()
		}
	}
}

// Leftover names a folder a swap left beside a skill folder.
func Leftover(name string) bool {
	return strings.HasPrefix(name, StagingPrefix) || strings.HasPrefix(name, OldPrefix)
}
