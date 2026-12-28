package shell

import (
	"path"
	"slices"
	"strings"
)

// Step is a change of folder, as StepPath reads it. Its zero value is no step.
type Step int

const (
	// StepCD is a cd without -P, where no option of the shell makes it follow links first.
	StepCD Step = iota + 1
	// StepCDPhysical is cd -P, and a cd under any option that makes it follow links first, such as set -P in
	// bash, and chaselinks (set -w) and chasedots in zsh.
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
//   - for a cd, the word -, which is the folder before this one, and a word that is + or - and then digits,
//     which zsh may take as an entry of its directory stack; to git -C each is a folder's name;
//   - StepCD with a ".." in a relative word from a dir that holds a "..", which only the disk reads;
//   - what SystemPath does not place, and a System or a Step that is none of those named.
//
// The caller settles these first, because the text does not show them. A cd with no word goes to HOME.
// ~, variables and globs are expanded. Where CDPATH is set, or not known to be unset, a relative word whose
// first part is neither "." nor ".." may name a folder elsewhere: do not ask. An option may let cd take its
// word as something else than a folder's name, such as cdable_vars in bash and cdablevars in zsh: where one
// is on, or not known to be off, do not ask.
//
// For StepCD, dir is the folder as the shell's own PWD has it: a shell started behind a link with no PWD set
// for it has the link followed. After a StepCDPhysical step the folder the line stands in has its links
// followed, which the answer need not show. Take that folder from the disk, or do not ask a later StepCD with
// a ".." from that answer, or from one worked out from it.
//
// Two cases the text gets wrong for StepCD on Linux and macOS. Where no folder is at the answer, bash outside
// POSIX mode and zsh take the word as written, behind the link. Where what stands before a ".." in word is no
// folder, bash and zsh may stay where they are or go elsewhere, though a folder is at the answer. So a guard
// looks for a folder at the answer and at what stands before each "..", and where one is missing takes the
// step as not placed. Git Bash was not looked at here: look there too.
func StepPath(s System, step Step, dir, word string) (string, error) {
	if step < StepCD || step > StepGitC || word == "" || step != StepGitC && (word == "-" || stackEntry(word)) ||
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
	case step == StepCDPhysical || step == StepCD && Relative(s, word) && dotDot(s, dir):
		return "", ErrUnplaced
	}
	return fromText(s, placed), nil
}

// stackEntry says whether word is + or - and then digits.
func stackEntry(word string) bool {
	return len(word) > 1 && (word[0] == '+' || word[0] == '-') && strings.Trim(word[1:], "0123456789") == ""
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
