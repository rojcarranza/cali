// Package skillstate names the state of one skill in one target and says what
// every command does in it (CALI-19 machine 2). Of turns four facts into one
// state; Table is the one place that says, per state, what status shows, what
// sync, update, remove and load do, and which command the agent hint names.
// A test fails when a state has no way out.
package skillstate

import (
	"strings"

	"github.com/rojcarranza/cali/internal/lock"
	"github.com/rojcarranza/cali/internal/source"
)

// LockFact is how the lock entry relates to the manifest entry.
type LockFact int

// Lock facts.
const (
	LockNone          LockFact = iota // no entry
	LockMatches                       // same source, path and ref
	LockRefChanged                    // same source and path, another ref in the manifest
	LockSourceChanged                 // another source or path in the manifest
)

// FolderFact is how the skill folder in a target relates to the locked copy.
type FolderFact int

// Folder facts.
const (
	FolderNone    FolderFact = iota // not there
	FolderPresent                   // there, but there is nothing to compare it with yet
	FolderSame                      // equals the stored copy of the locked tree
	FolderBehind                    // no edits, written from an older version than the lock
	FolderEdited                    // differs from the version it was written from, or is not a plain folder
)

// Facts are the four facts a skill's state is made of.
type Facts struct {
	Lock     LockFact
	Pristine bool // the stored copy of the locked tree exists
	Folder   FolderFact
	OnDemand bool // load: on-demand
}

// Name is one named state.
type Name string

// The states. Several can show the same label in status.
const (
	Healthy        Name = "healthy"          // locked, folder equals the lock
	Missing        Name = "missing"          // folder not there; sync installs it
	Idle           Name = "idle"             // on-demand, not loaded
	Behind         Name = "behind"           // unedited folder of an older version; sync moves it
	BehindOnDemand Name = "behind-on-demand" // the same for an on-demand skill; sync leaves it
	Modified       Name = "modified"         // the folder holds your edit
	BaseLost       Name = "base-lost"        // the stored copy of the lock is gone
	Unlocked       Name = "unlocked"         // in cali.yaml, not in cali.lock, a folder is there
	Foreign        Name = "foreign"          // not locked, and the folder differs from upstream
	RefChanged     Name = "ref-changed"      // cali.yaml names another ref than the lock
	SourceChanged  Name = "source-changed"   // cali.yaml names another source or path than the lock
)

// Of is the one function that decides a state.
func Of(f Facts) Name {
	switch f.Lock {
	case LockSourceChanged:
		return SourceChanged
	case LockRefChanged:
		return RefChanged
	}
	if f.Folder == FolderNone {
		if f.OnDemand {
			return Idle
		}
		return Missing
	}
	if f.Lock == LockNone {
		if f.Folder == FolderEdited {
			return Foreign
		}
		return Unlocked // same: sync adopts it; present: sync decides
	}
	if !f.Pristine {
		return BaseLost
	}
	switch f.Folder {
	case FolderBehind:
		if f.OnDemand {
			return BehindOnDemand
		}
		return Behind
	case FolderEdited:
		return Modified
	}
	return Healthy
}

// Command is a command that reads the table.
type Command string

// Commands.
const (
	Status Command = "status"
	Sync   Command = "sync"
	Update Command = "update"
	Remove Command = "remove"
	Load   Command = "load"
)

// Commands lists them in table order.
var Commands = []Command{Status, Sync, Update, Remove, Load}

// Act is what a command does for a skill in a state.
type Act string

// Acts.
const (
	Pass   Act = "pass"   // nothing to do
	Fix    Act = "fix"    // moves the skill out of this state
	Force  Act = "force"  // moves it out only with --force; a backup is kept
	Keep   Act = "keep"   // leaves the folder alone and says why
	Refuse Act = "refuse" // stops with an error
)

// Rule is everything the commands read about one state.
type Rule struct {
	Label   string          // what status prints in the STATE column
	Detail  string          // what status prints in the DETAIL column
	Next    Command         // the command the agent hint names; it must Fix or Force this state
	NextRun string          // that command as the agent hint prints it; <skill> stands for the skill
	Resting bool            // a state a skill may rest in: no finding, no way out needed
	Finding bool            // status --exit-code counts it
	Acts    map[Command]Act // status is always Pass or Keep: it only reads
	Why     string          // why sync, update or load keep or refuse, said once for every command
}

func acts(sync, update, remove, load Act) map[Command]Act {
	return map[Command]Act{Status: Pass, Sync: sync, Update: update, Remove: remove, Load: load}
}

// Table is the state-by-command table.
var Table = map[Name]Rule{
	Healthy: {Label: "ok", Resting: true, Acts: acts(Pass, Pass, Fix, Pass)},
	Missing: {Label: "missing", Next: Sync, NextRun: "cali sync", Finding: true,
		Acts: acts(Fix, Pass, Fix, Fix)},
	Idle: {Label: "on-demand", Finding: true, Resting: true, // a skill loaded when an agent needs it: no hint
		Acts: acts(Pass, Pass, Fix, Fix)},
	Behind: {Label: "behind", Detail: "no edits, written from an older version; run cali sync", Next: Sync, NextRun: "cali sync", Finding: true,
		Acts: acts(Fix, Fix, Fix, Keep), Why: "no edits, written from an older version; run cali sync"},
	BehindOnDemand: {Label: "behind", Detail: "no edits, written from an older version; run cali update --apply", Next: Update, NextRun: "cali update --apply", Finding: true,
		Acts: acts(Pass, Fix, Fix, Keep), Why: "no edits, written from an older version; run cali update --apply"},
	Modified: {Label: "modified", Next: Update, NextRun: "cali update", Finding: true, Resting: true,
		Acts: acts(Keep, Fix, Force, Keep), Why: "modified"},
	BaseLost: {Label: "base-lost", Detail: "run cali sync", Next: Sync, NextRun: "cali sync", Finding: true,
		Acts: acts(Fix, Fix, Force, Refuse), Why: "the stored copy of the locked version is gone; run cali sync"},
	Unlocked: {Label: "unlocked", Detail: "not in cali.lock yet; run cali sync", Next: Sync, NextRun: "cali sync", Finding: true,
		Acts: acts(Fix, Keep, Force, Refuse), Why: "not in cali.lock yet; run cali sync"},
	Foreign: {Label: "unlocked", Detail: "a folder is there that differs from upstream; move it aside or run cali remove --force <skill>, then cali add", Next: Remove,
		NextRun: "cali remove --force <skill>", Finding: true,
		Acts: acts(Keep, Keep, Force, Refuse), Why: "unmanaged: a folder is there that differs from upstream; move it aside, or run cali remove --force <skill>, then cali add"},
	RefChanged: {Label: "ref-changed", Detail: "cali.yaml names another ref than cali.lock; run cali update --apply", Next: Update, NextRun: "cali update --apply", Finding: true,
		Acts: acts(Keep, Fix, Fix, Pass), Why: "cali.yaml names another ref than cali.lock; run cali update --apply"},
	SourceChanged: {Label: "source-changed", Detail: "cali.yaml names another source or path than cali.lock; run cali remove <skill>, then cali add", Next: Remove,
		NextRun: "cali remove <skill>", Finding: true,
		Acts: acts(Keep, Keep, Fix, Refuse), Why: "cali.yaml names another source or path than cali.lock; run cali remove <skill>, then cali add"},
}

// Names lists every state, for tests.
func Names() []Name {
	return []Name{Healthy, Missing, Idle, Behind, BehindOnDemand, Modified, BaseLost, Unlocked, Foreign, RefChanged, SourceChanged}
}

// Hint returns the agent hint for the skill, with <skill> filled in.
func (r Rule) Hint(skill string) string { return strings.ReplaceAll(r.NextRun, "<skill>", skill) }

// LockOf compares a lock entry with the manifest's source, path and effective ref.
func LockOf(e lock.Entry, locked bool, spec source.Spec, ref string, opts source.Options) LockFact {
	switch {
	case !locked:
		return LockNone
	case !source.SameURL(e.Source, spec.URL, opts) || e.Path != strings.Trim(spec.Path, "/"):
		return LockSourceChanged
	case e.Ref != ref:
		return LockRefChanged
	}
	return LockMatches
}

// DetailFor is Detail with <skill> filled in.
func (r Rule) DetailFor(skill string) string { return strings.ReplaceAll(r.Detail, "<skill>", skill) }

// WhyFor is Why with <skill> filled in: what sync, update and load say when they keep or refuse.
func (r Rule) WhyFor(skill string) string { return strings.ReplaceAll(r.Why, "<skill>", skill) }
