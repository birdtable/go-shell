package shell

import (
	"path"
	"slices"
	"strings"
)

// Step is a change of folder, as StepPath reads it. Its zero value is no step.
type Step int

const (
	// StepCD is the cd of the shell, without -P and set -P.
	StepCD Step = iota + 1
	// StepCDPhysical is cd -P, and cd under set -P.
	StepCDPhysical
	// StepGitC is git -C.
	StepGitC
)

// StepPath is the folder that step comes to with the word word, from the folder dir, as a path of the system.
// dir is the folder the line stands in, and word is the step's folder after the shell's own expansion. The
// word is placed as SystemPath places it. Nothing is looked up: no disk, no process.
//
// A ".." in word is read by the step. StepCD takes it from the text, so link/.. is the folder that holds link.
// On SystemUnix StepCDPhysical and StepGitC keep it, and the system follows link first. On SystemWindows
// StepGitC takes it from the text, and StepCDPhysical is not placed: there the spelling of the word decides
// which folder Git Bash comes to.
//
// ErrUnplaced, with the answer "", is also the answer for:
//   - a dir that is not a full path, on every system;
//   - an empty word;
//   - the word - for a cd, which is the folder before this one; to git -C it is a folder's name;
//   - StepCD with a ".." in word from a dir that holds a "..", which only the disk reads;
//   - what SystemPath does not place, and a System or a Step that is none of those named.
//
// The caller settles these first, because the text does not show them. A cd with no word goes to HOME.
// ~, variables and globs are expanded. Where CDPATH is set, or not known to be unset, a relative word whose
// first part is neither "." nor ".." may name a folder elsewhere: do not ask. After cd -P, or cd under
// set -P, the folder the line stands in has its links followed, which the answer of StepCDPhysical need not
// show. Take that folder from the disk, or do not ask a later StepCD with a ".." from that answer, or from one
// worked out from it.
//
// One case the text gets wrong. On Linux and macOS, where no folder is at the answer of StepCD, bash outside
// POSIX mode and zsh take the word as written, behind the link. A guard that finds no folder there takes it
// as not placed.
func StepPath(s System, step Step, dir, word string) (string, error) {
	if step < StepCD || step > StepGitC || word == "" || word == "-" && step != StepGitC ||
		dir == "" || Relative(s, dir) {
		return "", ErrUnplaced
	}
	if _, err := SystemPath(s, "", dir); err != nil {
		return "", err
	}
	placed, err := SystemPath(s, dir, word)
	switch {
	case err != nil || !dotDot(s, word) || s == SystemUnix && step != StepCD:
		return placed, err
	case step == StepCDPhysical || step == StepCD && dotDot(s, dir):
		return "", ErrUnplaced
	}
	return fromText(s, placed), nil
}

// dotDot says whether a part of p is "..".
func dotDot(s System, p string) bool {
	if s == SystemWindows {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	return slices.Contains(strings.Split(p, "/"), "..")
}

// fromText takes each ".." of placed, a placed absolute path, from the text. The drive and the share stay.
func fromText(s System, placed string) string {
	switch {
	case s == SystemUnix:
		return path.Clean(placed)
	case driveLetter(placed):
		return placed[:2] + path.Clean(placed[2:])
	}
	parts := strings.SplitN(placed[2:], "/", 3)
	below := path.Clean("/" + strings.Join(parts[2:], "/"))
	return "//" + parts[0] + "/" + parts[1] + strings.TrimSuffix(below, "/")
}
