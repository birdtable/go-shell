package bash_test

import (
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// The text of the error names what the line has: an escape in a $'…' of a ${…/…} is not a quoted slash.
func TestCommandsSaysThatAnEscapeInAReplacementIsNotRead(t *testing.T) {
	t.Parallel()
	line := ": ${v/$'\\u0041'/}\n"
	refused(t, line)
	if _, err := bash.Commands(line, bash.Limits{}); err == nil || !strings.Contains(err.Error(), "escape that is not read") {
		t.Errorf("%q: %v, want an error about the escape", line, err)
	}
}

// A value for SECONDS is refused wherever it stands.
func TestCommandsRefusesAValueForSeconds(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`IFS=:; read -aSECONDS <<<'a[$(a)]'`, `read -a SECONDS <<<'a[$(a)]'`, `read 'SECONDS[0]' <<<'a[$(a)]'`,
		`SECONDS[0]='a[$(a)]'`, `SECONDS=('a[$(a)]')`, `SECONDS='a[$(a)]'`, `SECONDS+='a[$(a)]'`,
		`read SECONDS <<<'a[$(a)]'`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`SECONDS=0`, `read -a SECONDS <<<"$y"`, `EPOCHSECONDS='a[$(a)]'`, `read -a EPOCHSECONDS <<<'a[$(a)]'`,
	} {
		read(t, line, bash.Limits{})
	}
}

// The input of a statement around a read counts for it.
func TestCommandsRefusesInputThatAReadTakesFromAroundIt(t *testing.T) {
	t.Parallel()
	const doc = " <<'E'\na[$(a)]\nE\n"
	for _, line := range []string{
		`{ read OPTIND; } <<<'a[$(a)]'`, "{ read OPTIND; }" + doc, `while read OPTIND; do :; done <<<'a[$(a)]'`,
		"while read OPTIND; do :; done" + doc, `until read OPTIND; do :; done <<<'a[$(a)]'`,
		`if read OPTIND; then :; fi <<<'a[$(a)]'`, `for i in 1; do read OPTIND; done <<<'a[$(a)]'`,
		`case x in x) read OPTIND ;; esac <<<'a[$(a)]'`, `(read OPTIND) <<<'a[$(a)]'`,
		`f() { read OPTIND; }; f <<<'a[$(a)]'`, `f() { read OPTIND; }; g() { f; }; g <<<'a[$(a)]'`,
		`f() { read OPTIND; }; $n <<<'a[$(a)]'`, `f() { read OPTIND; } <<<'a[$(a)]'; f`,
		`x=OPTIND; { read "$x"; } <<<'a[$(a)]'`, `{ read -u 3 OPTIND; } 3<<<'a[$(a)]'`,
		`{ read OPTIND <&3; } 3<<<'a[$(a)]'`, `exec <<<'a[$(a)]'; read OPTIND`,
		`exec 3<<<'a[$(a)]'; read -u 3 OPTIND`, `eval 'read OPTIND' <<<'a[$(a)]'`, `bash -c 'read OPTIND' <<<'a[$(a)]'`,
		`read OPTIND; cat <<<'a[$(a)]'`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`{ read x; } <<<'a[$(a)]'`, `f() { read x; }; f <<<'a[$(a)]'`, "while read -r line; do :; done" + doc,
		`echo 'a[$(a)]' | { read OPTIND; }`, `{ read OPTIND; } < <(echo 'a[$(a)]')`, `{ read OPTIND; } <file`,
		`{ read OPTIND; } <<<"$y"`,
	} {
		read(t, line, bash.Limits{})
	}
}

// The words behind a function with a wrapper's name count too.
func TestCommandsRefusesWhatAFunctionNamedAsAWrapperTakes(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`nice() { read OPTIND; }; nice x <<<'a[$(a)]'`, `env() { read OPTIND; }; env x <<<'a[$(a)]'`,
		`declare -i OPTARG; env() { getopts a: o -a "$@"; }; env 'a[$(a)]'`, `command exec <<<'a[$(a)]'; read OPTIND`,
		`f() { read OPTIND; }; nice x <<<'a[$(a)]'`,
	} {
		refused(t, line)
	}
	read(t, `nice() { read x; }; nice x <<<'a[$(a)]'`, bash.Limits{})
}

// A select counts as a read with no name does.
func TestCommandsRefusesALineThatSelectGivesAnInteger(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`declare -i REPLY; select v in a; do break; done <<<'a[$(a)]'`,
		"declare -i REPLY; select v in a; do break; done <<'E'\na[$(a)]\nE\n",
		`declare -i REPLY; f() { select v in a; do break; done; }; f <<<'a[$(a)]'`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`select v in a; do break; done <<<'a[$(a)]'`, `declare -i REPLY; for v in a; do :; done <<<'a[$(a)]'`,
		`declare -i REPLY; select v in a; do break; done <<<"$y"`,
	} {
		read(t, line, bash.Limits{})
	}
}

// An eval or trap script that gives a name an attribute counts for a value before it.
func TestCommandsRefusesAValueThatStandsBeforeItsNameIsAnInteger(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`f() { x='a[$(a)]'; }; eval 'declare -i x'; f`, `for i in 1 2; do x='a[$(a)]'; eval 'declare -i x'; done`,
		`f() { x='a[$(a)]'; }; trap 'declare -i x' USR1; kill -USR1 $$; f`,
		`f() { r='a[$(a)]'; }; eval 'declare -n r=OPTIND'; f`,
		`o=-i; f() { x='a[$(a)]'; }; eval 'declare $o x'; f`, `o=-i; f() { x='a[$(a)]'; }; eval "declare $o x"; f`,
		`o=-i; f() { x='a[$(a)]'; }; eval 'declare "$o" x'; f`, `o='-i x'; f() { x='a[$(a)]'; }; eval 'declare $o'; f`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`f() { x='a[$(a)]'; }; eval 'declare -r x'; f`, `x='a[$(a)]'; eval 'declare "$y"'`,
		`x='a[$(a)]'; eval 'declare x'`, `declare -i n; eval 'echo'; x='a[$(a)]'`, `x='a[$(a)]'; bash -c 'declare -i x'`,
	} {
		read(t, line, bash.Limits{})
	}
}

// An integer OPTARG counts under a getopts.
func TestCommandsRefusesAnArgumentThatGetoptsGivesAnInteger(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`declare -i OPTARG; getopts a: o -a 'a[$(a)]'`, `declare -i OPTARG; set -- -a 'a[$(a)]'; getopts a: o`,
		`declare -i OPTARG; f() { getopts a: o "$@"; }; f -a 'a[$(a)]'`,
		`q='a[$(a)]'; declare -i OPTARG; set -- -a "$q"; getopts a: o "$@"`,
		`declare -i OPTARG; args=(-a 'a[$(a)]'); getopts a: o "${args[@]}"`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`getopts a: o -a 'a[$(a)]'`, `declare -i OPTARG; getopts a: o -a 1`, `declare -i OPTARG; getopts a: o "$@"`,
		`args=(-a 'a[$(a)]'); getopts a: o "${args[@]}"`, `x='a[$(a)]'; declare -i OPTARG; getopts a: o -a 1`,
	} {
		read(t, line, bash.Limits{})
	}
}

// A builtin that comes from an expansion is given, marked as not literal.
func TestCommandsMarksABuiltinFromAnExpansionAsNotLiteral(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`c=declare; $c -i x; x='a[$(a)]'`, `{declare,${q}-i} x; x='a[$(a)]'`, `{declare,-i}$q x; x='a[$(a)]'`,
	} {
		cmds, err := bash.Commands(line, bash.Limits{})
		if err != nil || len(cmds) == 0 || cmds[0].Literal {
			t.Errorf("%q: %+v, %v, want a first command that is not literal", line, cmds, err)
		}
	}
}

// mapfile and readarray count as read -a does.
func TestCommandsRefusesALineThatMapfileGivesAnInteger(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`declare -ai x; mapfile x <<<'a[$(a)]'`, `declare -ai x; readarray -t x <<<'a[$(a)]'`,
		`mapfile SECONDS <<<'a[$(a)]'`, `declare -ai MAPFILE; mapfile <<<'a[$(a)]'`,
		`declare -ai x; { mapfile x; } <<<'a[$(a)]'`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`mapfile x <<<'a[$(a)]'`, `declare -ai x; mapfile y <<<'a[$(a)]'`, `declare -ai x; mapfile x <<<"$y"`,
	} {
		read(t, line, bash.Limits{})
	}
}

// The input of every statement counts where the line has a read of an integer.
func TestCommandsRefusesTheInputOfAnyStatementBesideAReadOfAnInteger(t *testing.T) {
	t.Parallel()
	const doc = " <<'E'\na[$(a)]\nE\n"
	for _, line := range []string{
		`bash 3<<<'a[$(a)]' <<<'read -u 3 OPTIND'`, "bash -s 3<<<'a[$(a)]' <<'E'\nread OPTIND <&3\nE\n",
		`trap 'read OPTIND' EXIT; exit <<<'a[$(a)]'`, `trap 'read OPTIND' EXIT; command exit <<<'a[$(a)]'`,
		`f() { read OPTIND; }; trap f EXIT; exit <<<'a[$(a)]'`, `trap 'read OPTIND' EXIT; logout <<<'a[$(a)]'`,
		`trap 'read OPTIND' RETURN; . /dev/null <<<'a[$(a)]'`, `trap 'read OPTIND' RETURN; source /dev/null <<<'a[$(a)]'`,
		`set -T; trap 'read OPTIND' RETURN; f() { return <<<'a[$(a)]'; }; f`,
		`f() { read OPTIND; }; compgen -F f <<<'a[$(a)]'`,
		`f() { read OPTIND; }; mapfile -c 1 -C f y <<<'a[$(a)]'`,
		`command_not_found_handle() { read OPTIND; }; nosuch <<<'a[$(a)]'`,
		`: {fd}<<<'a[$(a)]'; read -u "$fd" OPTIND`, `trap 'read OPTIND' ERR; false <<<'a[$(a)]'`,
		`c=t; declare -ai x; mapfile -$c x <<<'a[$(a)]'`, `c=t; declare -ai x; readarray -$c x <<<'a[$(a)]'`,
		`cat <<<'a[$(a)]' 2>"$(read OPTIND; echo /dev/stderr)"`,
		`: 3<<<'a[$(a)]' >"$(read -u 3 OPTIND; echo /dev/null)"`,
		`: <<<'a[$(a)]' 3<<<"$(read OPTIND)"`, `: <<<'a[$(a)]' 3< <(read OPTIND)`,
		`f() { read OPTIND; }; jobs -x f <<<'a[$(a)]'`,
		`set -m; trap 'read OPTIND' CHLD; sleep 0.2 & wait <<<'a[$(a)]'`,
		"read OPTIND </dev/null; x=$(cat <<'E'\n'\nE\n)'; ) ; { read OPTIND; } <<<\"a[\\$(a)]\" #'\n",
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`bash 3<<<'a[$(a)]' <<<'read -u 3 x'`, `trap 'read x' EXIT; exit <<<'a[$(a)]'`,
		`f() { read x; }; compgen -F f <<<'a[$(a)]'`, `f() { read x; }; mapfile -C f y <<<'a[$(a)]'`,
		`command_not_found_handle() { read x; }; nosuch <<<'a[$(a)]'`, `: {fd}<<<'a[$(a)]'; read -u "$fd" x`,
		`declare -ai x; mapfile -t y <<<'a[$(a)]'`,
		`cat <<<'a[$(a)]' 2>"$(read x; echo /dev/stderr)"`,
		`: 3<<<'a[$(a)]' >"$(read -u 3 x; echo /dev/null)"`,
		`: <<<'a[$(a)]' 3<<<"$(read x)"`, `: <<<'a[$(a)]' 3< <(read x)`,
		`f() { read x; }; jobs -x f <<<'a[$(a)]'`,
		`set -m; trap 'read x' CHLD; sleep 0.2 & wait <<<'a[$(a)]'`,
		`read OPTIND; cat <<<a`, "read OPTIND; cat <<'E'\nb\nE\n", "cat" + doc, `cat <<<'a[$(a)]'`,
		"read y </dev/null; x=$(cat <<'E'\n'\nE\n)'; ) ; { read y; } <<<\"a[\\$(a)]\" #'\n",
	} {
		read(t, line, bash.Limits{})
	}
}
