package bash_test

import (
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// Bash takes the quoting off what it evaluates as arithmetic, and a <( or >( that is left there runs.
func TestCommandsRefusesAPairThatArithmeticMayRun(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`((a[<\(a\)]))`, `((a[\<\(a\)]))`, `((a['<''(a)']))`, `((a["<""(a)"]))`, `((a['<'\(a')']))`, "((a[<\\\n(a)]))",
		`((a[$'<(a)']))`, `((a[$'\x3c(a)']))`, `a=([$'\x3c(a)']=1)`, `let $'a[<(a)]'`, `let $'a[\x3c(a)]'`,
		`let 'a[<''(a)]'`, `OPTIND=$'a[\x3c(a)]'`, `((a[<(a)]))`, `((a['<'"(a)"]))`,
		`((a['<'$q]))`, `((a[0<$q]))`, `let "a[<$q]"`, `OPTIND="a[<$q]"`, `let "a[$q(a)]"`, `((a[i<$n]))`,
		`a[i<(b+1)]=1`, `x='[<(]'; ((n))`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`((a[0 < $q]))`, `((i<(n+1)))`, `((i<$n))`, "((i<(n+1) &&\n j<2))", `a[i<=(b+1)]=1`, `a[i < (b+1)]=1`, `echo $[0<(a)]`,
		`x='a[<(a)]'`, `read x <<<'a[<(a)]'`,
	} {
		read(t, line, bash.Limits{})
	}
}

// A text that the line gives elsewhere counts where the line evaluates a name or an expansion.
func TestCommandsRefusesATextThatAnEvaluatedPlaceMayGet(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		// An expansion inside the […] of the place.
		`p='$(a)'; ((a[$p]))`, `p='$(a)'; echo $((a[$p]))`, `p='$(a)'; echo $[a[$p]]`, `p='$(a)'; ((a[$p]++))`,
		`p='$(a)'; for ((;a[$p];)); do :; done`, `p='$(a)'; echo ${s:a[$p]}`, `p='$(a)'; let "a[$p]"`, `p='$(a)'; [[ a[$p] -eq 0 ]]`,
		`p='$(a)'; unset "a[$p]"`, `p='$(a)'; read "a[$p]"`, `p='$(a)'; declare "a[$p]=1"`, `p='$(a)'; OPTIND="a[$p]"`,
		`p='<(a)'; a=([$p]=1)`, `p='$(a)'; let "]$p["`, `awk='{print $1}'; ((a[$i]++))`,
		`p='$(a)'; let a[$p]`, `p='$(a)'; let a[$p]=1`, `p='$(a)'; let a[$p]++`, `p='$(a)'; let x=a[$p]`,
		`p='$(a)'; declare a[$p]=1`, `p='$(a)'; typeset a[$p]=1`, `p='$(a)'; f() { local a[$p]=1; }; f`,
		// A name from an expansion.
		`x='a[$(a)]'; let "$x"`, `x='a[$(a)]'; [[ $x -eq 0 ]]`, `x='a[$(a)]'; unset "$x"`, `x='a[$(a)]'; read "$x"`,
		`x='a[$(a)]'; declare "$x=1"`, `x='a[$(a)]'; printf -v OPTIND %s "$x"`, `x='a[$(a)]'; OPTIND=$x`,
		`x='a[$(a)]'; declare -i n=$x`, `x='a[$(a)]'; read OPTIND <<<$x`, `x='a[$(a)]'; echo "$x" | { read OPTIND; }`,
		`x='a[$(a)]'; a[$x]=1`, `x='a[$(a)]'; echo ${a[$x]}`, `x='a[$(a)]'; echo ${!x}`,
		// A name that the place reads.
		`x='a[$(a)]'; ((x))`, `x='a[$(a)]'; echo ${#b[x]}`, `x='a[$(a)]'; echo ${!b[x]}`, `x='a[$(a)]'; [[ 'x' -eq 0 ]]`,
		`x='a[$(a)]'; declare -i n; read n <<<x`, `x='a[$(a)]'; printf -v OPTIND %s x`, `x='a[$(a)]'; for OPTIND in x; do :; done`,
		// What gives the text.
		`env 'x=a[$(a)]' bash -c '((x))'`, `sudo 'x=a[$(a)]' bash -c '((x))'`, `/bin/echo 'a[$(a)]' | { read OPTIND; }`,
		`env printf '%s' 'a[$(a)]' | { read OPTIND; }`, `echo 'a[$(a)]' | { read OPTIND; }`, `{ read OPTIND; } < <(echo 'a[$(a)]')`,
		`(($(echo 'a[$(a)]')))`, `[[ $(echo 'a[$(a)]') -eq 0 ]]`, `let "$(echo 'a[$(a)]')"`, `OPTIND=$(echo 'a[$(a)]')`,
		`x=$(echo 'a[$(a)]'); ((x))`, `(($(cat <<<'a[$(a)]')))`, `cat <<<'a[$(a)]' | { read x; ((x)); }`,
		"read x; ((x)); cat <<'E'\na[$(a)]\nE\n", `{ x=$(cat); ((x)); } <<<'a[$(a)]'`, `f() { x=$(cat); ((x)); }; f <<<'a[$(a)]'`,
		`true; f() { (($1)); }; f 'a[$(a)]'`, `set -- 'a[$(a)]'; (($1))`, `set -- 'a[$(a)]'; [[ $1 -eq 0 ]]`,
		`f() { let "$1"; }; f 'a[$(a)]'`, `f() { local -i n=$1; }; f 'a[$(a)]'`,
		// A here-document or here-string, whatever command it feeds.
		`cat <<<'a[$(a)]' | { x=$(cat); ((x)); }`, `cat <<<'a[$(a)]' | ( x=$(cat); ((x)) )`,
		`cat <<<'a[$(a)]' | if x=$(cat); then ((x)); fi`, "cat <<'E' | { x=$(cat); ((x)); }\na[$(a)]\nE\n",
		`cat <<<'a[$(a)]' | bash -c 'x=$(cat); ((x))'`, `exec <<<'a[$(a)]'; x=$(cat); ((x))`, `exec <<<'a[$(a)]'; (($(cat)))`,
		`exec 3<<<'a[$(a)]'; x=$(cat <&3); ((x))`, `bash -c 'x=$(cat); ((x))' <<<'a[$(a)]'`, `env bash -c '(($(cat)))' <<<'a[$(a)]'`,
		`tee >(x=$(cat); ((x))) <<<'a[$(a)]'`, `{ cat <<<'a[$(a)]'; } | { x=$(cat); ((x)); }`,
		`coproc cat <<<'a[$(a)]'; x=$(cat <&"${COPROC[0]}"); ((x))`, "((n++)); cat > f <<'E'\na[$(a)]\nE\n",
		// A name that a declaration is given, or a value that may run.
		`x='OPTIND=a[$(a)]'; readonly "$x"; export "$x"`,
		// A (…) value from an expansion.
		`p='($(a))'; declare -a b="$p"`, `p='(<(a))'; declare -a b=$p`, `declare -a a; p='($(a))'; declare a="$p"`,
		`declare -a b="$(echo '($(a))')"`,
		// getopts.
		`set -- -n 'a[$(a)]'; getopts n: o; n=$OPTARG; ((n))`, `f() { getopts n: o; n=$OPTARG; ((n)); }; f -n 'a[$(a)]'`,
		`getopts a: o -a 'a[$(a)]'; y=$OPTARG; ((y))`, `getopts a: o -a 'a[$(a)]'; y=OPTARG; ((y))`,
		// A declaration whose names or options an expansion gives.
		`local -n r=$1; x='a[$(a)]'`, `declare -i x=1 y=$z; echo 'a[$(a)]'`, `declare "$o"; x='[$y]'`, `x='a[$(a)]'; eval 'declare "$y"'`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`((a[i]++)); awk='{print $1}'`, `x='cost: $5'; ((n++))`, `((p)); a[$p]=1`, `x='a[$(a)]'; echo $((1+2))`,
		`x='a[$(a)]'; echo ${#x} $((2#1)) $(($#+$?))`, "echo $((1+2)); cat > f <<'E'\na[$(a)]\nE\n",
		`x='a[$(a)]'`,
	} {
		read(t, line, bash.Limits{})
	}
}

// A value behind a subscript is read as one behind a plain name is, and a name ends at its =.
func TestCommandsReadsTheValueBehindASubscript(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`x='($(a))'; declare a[1]=$x`, `x='($(a))'; declare a[1]="$x"`, `x='($(a))'; declare a[1]='($(a))'`,
		`p='$(a)'; declare -a m="([$p]=1)"`,
		// An expansion right behind the = may give the (.
		`p='$(a)'; declare -a m="$o([$p]=1)"`, `p='$(a)'; declare -a m="${o}([$p]=1)"`, `o='('; p='$(a)'; declare -a n="$o[$p]=1)"`,
		// An = in a subscript does not give the value.
		`x='($(a))'; declare a[i=1]=$x`, `declare b[i=1]='($(a))'`, `declare c[1+=0]=$x`, `x='($(a))'; declare "d[i=1]=$x"`,
	} {
		refused(t, line)
	}
	for _, line := range []string{
		`f() { local m="[$1]"; echo 'costs $5'; }`, `declare a[1]="[$x]"; echo 'costs $5'`,
	} {
		read(t, line, bash.Limits{})
	}
}

// let behind command or builtin, as \let or after an assignment evaluates its words as let does.
func TestCommandsRefusesWhatLetMayGetBehindAWrapper(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`x='a[$(a)]'; command let x`, `x='a[$(a)]'; builtin let x`, `x='a[$(a)]'; \let x`, `x='a[$(a)]'; a=1 let x`,
		`p='$(a)'; command let "a[$p]"`, `command let '0<(a)'`,
	} {
		refused(t, line)
	}
}

// ${!x[0]} reads the name that the element holds, and so does ${!x[@]} with an operator behind it.
func TestCommandsRefusesATextThatAnIndirectElementMayGet(t *testing.T) {
	t.Parallel()
	for _, line := range []string{`x=('a[$(a)]'); echo ${!x[0]}`, `x=('a[$(a)]'); echo ${!x[@]:-y}`} {
		refused(t, line)
	}
	read(t, `x='a[$(a)]'; echo ${!y[@]} ${!y[*]}`, bash.Limits{})
}

// ${…@P} expands a value as a prompt.
func TestCommandsRefusesAPromptExpansion(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`echo ${x@P}`, `echo ${a[1]@P}`, `echo "${a[@]@P}"`, `echo ${@@P}`, `((${x@P}))`, `echo ${x@P"y"}`,
	} {
		refused(t, line)
	}
	for _, line := range []string{`echo ${x@Q} ${x@A}`} {
		read(t, line, bash.Limits{})
	}
}

// An extended pattern outside ${…} that holds a substitution or a ${…} is refused.
func TestCommandsRefusesASubstitutionInAnExtendedPattern(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`[[ x == @($(a)) ]]`, `echo @($(a))`, `case x in @($(a))) ;; esac`, "echo ?(`a`)", `echo *(<(a))`, `echo +(>(a))`,
		`echo !(${x@P})`, `echo @($((a[$p])))`, "echo @($\\\n(a))",
	} {
		refused(t, line)
	}
	for _, line := range []string{`[[ $f == *.@(js|ts) ]]`, `case $x in @(a|$y)) ;; esac`, `echo ${x#@($(a))}`} {
		read(t, line, bash.Limits{})
	}
}
