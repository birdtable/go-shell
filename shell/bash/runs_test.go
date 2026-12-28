package bash_test

import (
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

func TestCommandsRefusesWhatMayRunUnlisted(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		// A <( or >( kept as text.
		`echo ${u:-<(a)}`, `echo "${u:->(a)}"`, `echo ${x#<(a)}`, `echo "${x%%>(a)}"`, `echo ${x/<(a)/b}`,
		`echo ${x//b/>(a)}`, `echo ${x^^<(a)}`, "echo ${u:-<\\\n(a)}", `[[ $x =~ (<(a)) ]]`, `[[ $x =~ (>(a)) ]]`,
		`echo ${u:-\\<(a)}`,
		// A declaration of a value put into a text.
		`z=; eval "set -- 'v=(\$(echo ran >&2))'$z"; declare -a m="${1#v=}"`,
		`x='$(a)'; declare -a "m=($x)"`, `x='$(a)'; declare -a m="( $x )"`, `x='$(a)'; declare -a "m=([0]=$x)"`,
		`x='$(a)'; declare -a "m[0]=($x)"`, `for x in '$(a)'; do declare -a "m=($x)"; done`,
		`x='=($(a))'; declare -a "m$x"`, `m=(); x='=($(a))'; declare "m$x"`, `s='=($(a))'; declare -a "m$s"`,
		`x='-a m=($(a))'; declare $x`, `a='m=('; b='$(a))'; declare -a "$a$b"`, `x='m=($(a))'; local -a "$x"`,
		`x='m=($(a))'; export -a "$x"`, `x='m=($(a))'; readonly -a "$x"`, `printf '$x'; local "$1"`,
		`declare -a 'm[i=1]=($(a))'`, `m=(); declare 'm[i=1]=($(a))'`, `m=(); declare m[i=1]='($(a))'`,
		`x='m[i=1]=($(a))'; declare -a "$x"`,
		// An extended pattern that may end elsewhere, and a command that starts with one.
		`case x in @(a")"b)) ;; esac`, `[[ x == @('b)c'|x) ]]`, `[[ x == @(\(*|x) ]]`, `case x in @('((')) ;; esac`,
		`!(a)`, `true; !(a) && :`, `if !(a); then :; fi`, `x=$(!(a))`, `eval '!(a)'`,
		// Builtins that run a text.
		`compgen -W '$(a)'`, `compgen -W 'a b' -- "$x"`, `compgen -W"$x"`, `command compgen -C a`,
		`builtin compgen -F f`, `compgen -o default -W x`, `o=-W; compgen $o x`, `compgen -c "$x"`,
		`mapfile -C a -c 1 m`, `readarray -tC a m`, `mapfile "$x"`, `jobs -x a b`, `jobs "$o" a`,
		`fc`, `fc -s`, `fc -e a 1`, `fc -ls`, `fc 1 -l`, `hash -p /bin/a b`, `hash "$o" b`, `hash $x`, `jobs $x`,
		`alias a=b`, `alias "$x"`, `BASH_ALIASES[a]=b`, `BASH_CMDS[a]=/bin/b`, `declare BASH_CMDS[a]=/bin/b`,
		`read BASH_ALIASES`,
		// What switches ! expansion on.
		`set -H`, `set -o histexpand`, `set -eH`, `shopt -so histexpand`, `shopt -o -s histexpand`,
		`bash -H -c a`, `bash -o histexpand -c a`, `SHELLOPTS=history:histexpand bash -c a`,
		`env SHELLOPTS=histexpand bash -c a`, `export SHELLOPTS=histexpand`,
		`set $o -H`, `set "$x" -o histexpand`, `set $o histexpand`, `set -H"$x"`, `command set $o -H`,
		`o=-o; set $o errexit -H`, `o=-o; set $o errexit -o histexpand`, `o=-euo; set $o pipefail -H`,
		`o=-so; shopt $o histexpand`, `shopt -s "$o" histexpand`, `shopt -s histexpand`,
		// A descriptor read as a script.
		`. /dev/stdout 1<<<'a'`, `. /dev/stderr 2<<<'a'`,
		`. /dev/stdin <<<'a'`, `source /dev/fd/3 3<<<'a'`, `command . /dev/stdin <<<'a'`,
		`builtin source /proc/self/fd/0`, `. -- /proc/thread-self/fd/0`, `echo a | . /dev/stdin`,
	} {
		refused(t, line)
	}
}

func TestCommandsReadsTheNeighbourOfWhatMayRunUnlisted(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`echo ${u:-"<(a)"}`, `echo ${x#'>(a)'}`, `[[ $x =~ '<(a)' ]]`, `echo ${u:-$(a)}`, `diff <(a) <(b)`,
		`declare "$k=$v"`, `export "$line"`, `x='$(a)'; local m="[$1]"`, `x='$(a)'; local y="$1"`,
		`x='$(a)'; export "$line"`, `[[ $f == *.@(js|ts) ]]`, `case $x in @(a|$y)) ;; esac`, `! (a)`,
		`compgen -A function`, `compgen -c`, `compgen -c -- "$x"`, `mapfile -t m`, `readarray -t -n 1 m`,
		`jobs -l`, `jobs "$x"`, `fc -l`, `fc -ln -5`, `hash`, `hash -r`, `hash "$x"`, `alias`, `alias -p`,
		`alias ll`, `set -h`, `set +H`, `set -o history`, `shopt -uo histexpand`, `shopt -s extglob`,
		`SHELLOPTS=xtrace bash -c a`, `history`, `complete -F f a`, `. ./env.sh`, `source <(tool completion bash)`,
		`set -- "$x"`, `set $line`, `set "$x" -e`, `set -- "$x" -H`, `set "$x" +o histexpand`, `set $o`,
		`set -o "$x"`, `set $o errexit`,
		`set $o pipefail -e`, `shopt -o -s "$x"`, `command -v fc`, `command -V fc`, `[[ $x =~ \<(a|b) ]]`,
		`echo ${u:-\<(a)}`, `hash -- "$a" "$b"`, `hash git "$x" ls`,
	} {
		read(t, line, bash.Limits{})
	}
}
