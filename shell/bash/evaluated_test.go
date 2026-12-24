package bash_test

import (
	"errors"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

func TestCommandsRefusesAWordThatIsEvaluatedAgain(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`let 'a[$(a)]'`, `let x='a[$(a)]'`, `[[ 'a[$(a)]' -eq 1 ]]`, `[[ 1 -lt 'a[$(a)]' ]]`, `[[ -v 'a[$(a)]' ]]`,
		`test -v 'a[$(a)]'`, `[ -v 'a[$(a)]' ]`, `printf -v 'a[$(a)]' x`, `printf -v'a[$(a)]' x`, `read 'a[$(a)]'`,
		`read -p x 'a[$(a)]'`, `declare 'a[$(a)]=1'`, `declare a\[\$\(a\)\]=1`, `typeset 'a[$(a)]'`,
		`f() { local 'a[$(a)]=1'; }`, `export 'a[$(a)]'`, `getopts x 'a[$(a)]'`, `wait -n -p 'a[$(a)]'`,
		`declare -i x='a[$(a)]'`, `typeset -n r='a[$(a)]'`, `declare -ai x=('a[$(a)]')`,
		`builtin read 'a[$(a)]'`, `command printf -v 'a[$(a)]' x`, `builtin declare -i x='a[$(a)]'`, `command let 'a[$(a)]'`,
		`read "a[\$(a)]"`, `read $'a[\x24(a)]'`,
		`unset 'a[$(a)]'`, `unset -v 'a[$(a)]'`, `unset -- 'a[$(a)]'`, "unset x 'a[`a`]'", `unset a\[\$\(a\)\]`,
		`builtin unset 'a[$(a)]'`, `command unset 'a[$(a)]'`,
		`unset -$n 'a[$(a)]'`, `unset "-$n" 'a[$(a)]'`, `unset -$(printf v) 'a[$(a)]'`, `unset -v$n 'a[$(a)]'`,
		`unset -f 'a[$(a)]'`, `unset -n 'a[$(a)]'`, `unset -$n -f 'a[$(a)]'`,
	} {
		if got, err := bash.Commands(line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
			t.Errorf("%q: %v, %v, want ErrUnparsed", line, got, err)
		}
	}
}

func TestCommandsReadsAWordThatIsNotEvaluatedAgain(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`read 'x'`, `declare 'a[1]'=1`, `printf -v 'a[1]' x`, `[[ "$n" -eq 1 ]]`, `read "a[$i]"`,
		`declare -i x="a[$i]"`, `x='a[$(a)]'`, `declare x='a[$(a)]'`, `declare x; x='a[$(a)]'`,
		`unset 'a[1]'`, `unset "a[$i]"`, `unset -f name`, `unset -n name`, `unset -$n x`, `readonly 'a[$(a)]=1'`, `read -a 'a[$(a)]'`, `test 'a[$(a)]' -eq 1`,
		`read -p '[y/$n] ' x`, `printf -v x '[$y]'`, `[[ 'a[$(a)]' == x ]]`, `echo 'a[$(a)]'`, `getopts 'a[$]' name`,
	} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v, want it read", line, err)
		}
	}
}

// Bash reads these again after the line has read them: as arithmetic, for an integer, or as what an
// option that the line does not show makes of them.
func TestCommandsRefusesAWordThatMayBeEvaluatedLater(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`OPTIND='a[$(a)]'`, `HISTCMD='a[$(a)]'`, `RANDOM='a[$(a)]'`, `SRANDOM='a[$(a)]'`, `OPTIND+='a[$(a)]'`, `export OPTIND='a[$(a)]'`, `readonly OPTIND='a[$(a)]'`, `builtin export OPTIND='a[$(a)]'`, `command declare OPTIND='a[$(a)]'`,
		`for OPTIND in 'a[$(a)]'; do :; done`, `printf -v OPTIND %s 'a[$(a)]'`, `read OPTIND <<<'a[$(a)]'`, `declare -i x; : ${x:='a[$(a)]'}`,
		`declare -i x; x='a[$(a)]'`, `typeset -i x; x+='a[$(a)]'`, `f() { local -i x; x='a[$(a)]'; }`, `declare -i x; export x='a[$(a)]'`, `declare -ai x; x=('a[$(a)]')`, `declare -ai x; x[0]='a[$(a)]'`, `builtin declare -i x; x='a[$(a)]'`, `declare -n r=OPTIND; r='a[$(a)]'`, `declare -n r; r=OPTIND; r='a[$(a)]'`,
		`declare -$x y='a[$(a)]'`, `declare $m y='a[$(a)]'`, `export $m y='a[$(a)]'`, `read -$n 'a[$(a)]'`, `printf $n -v 'a[$(a)]' x`, `wait $n -p 'a[$(a)]' -n`, `printf $n 'a[$(a)]' x`, `test $n 'a[$(a)]'`, `[ $n 'a[$(a)]' ]`,
		`unset "$n"'$(a)]'`, `unset 'a[$(a)'"$n"`, `read "$n"'$(a)]'`, `printf -v 'a[$(a)'"$n" x`, `let 'a[$(a)'"$n"`, `[[ 'a[$(a)'"$n" -eq 1 ]]`, `test -v 'a[$(a)'"$n"`, `unset $(a)'$(a)]'`,
		`export -$m x='($(a))'`, `readonly -$m x='($(a))'`,
		`read $x <<<'a[$(a)]'`, `read -r "$x" <<<'a[$(a)]'`, `command read $x <<<'a[$(a)]'`, `read -a "$x" <<<'a[$(a)]'`, `printf -v "$x" %s 'a[$(a)]'`,
		`eval "declare -i x"; x='a[$(a)]'`, `eval 'declare -n r=OPTIND'; r='a[$(a)]'`,
		`LINENO+='a[$(a)]'`, `BASHPID+='a[$(a)]'`,
		`\declare -i x; x='a[$(a)]'`, `declare \-i x; x='a[$(a)]'`, `declare $'\x2di' x; x='a[$(a)]'`, `declare -ai x; x=('a[$(a)]')`, `declare {-i,x}; x='a[$(a)]'`, `declare -{i,x} y; y='a[$(a)]'`, `\read OPTIND <<<'a[$(a)]'`, `read OPTIN\D <<<'a[$(a)]'`,
		`export 'OPTIND=a[$(a)]'`, `export "OPTIND"='a[$(a)]'`, `declare -i x; export 'x=a[$(a)]'`, `declare 'OPTIND=a[$(a)]'`, `declare '-i' 'x=1'; x='a[$(a)]'`,
		`m=-i; declare +x $m y='a[$(a)]'`, `m=a; export +f -$m x='($(a))'`, `m=i; declare +x -$m y='a[$(a)]'`,
		`export x $n='a[$(a)]'`, `export OPTIN$n='a[$(a)]'`, `declare x OPTIN$n='a[$(a)]'`, `typeset OPTIN$n='a[$(a)]'`, `f() { local OPTIN$n='a[$(a)]'; }`, `readonly OPTIN$n='a[$(a)]'`,
		`declare -i {x,y}; x='a[$(a)]'`, `declare -i $n; x='a[$(a)]'`, `declare -i "$n"; read x <<<'a[$(a)]'`,
		`command read OPTIND <<<'a[$(a)]'`, `builtin printf -v OPTIND %s 'a[$(a)]'`, `command -p read OPTIND <<<'a[$(a)]'`,
		`{declare,{-i,x}}; x='a[$(a)]'`, `{declare,-i{,}} x; x='a[$(a)]'`, `{{declare,-i},x}; x='a[$(a)]'`, `{read,{-r,OPTIND}} <<<'a[$(a)]'`, `read -t "${a[@]}" -p '[$x] ' line`, `read -t "${!x}" -p '[$x] ' line`, `read -t "${x:-$@}" -p '[$x] ' line`, `read -d"$e" -p '[$x] ' line`, `read -rd"$e" -p '[$x] ' line`, `declare "$o" "$n"; x='a[$(a)]'`, `declare -i REPLY; read <<<'a[$(a)]'`, `declare -i REPLY; read -r <<<'a[$(a)]'`, `declare -i n; declare n='a[$(a)]'`, `local OPTIND='a[$(a)]'`,
		`declare -ai x; read -ax <<<'a[$(a)]'`, `read -aOPTIND <<<'a[$(a)]'`, `read -raOPTIND <<<'a[$(a)]'`, `n='-i x'; declare $n; x='a[$(a)]'`, `declare -r $n; x='a[$(a)]'`, `{declare,-i}{,} x; x='a[$(a)]'`, `{d,-}{eclare,i} x; x='a[$(a)]'`, `{d..d}eclare -i x; x='a[$(a)]'`,
		`set -- -i x; declare "$@"; x='a[$(a)]'`, `n='-i x y'; declare $n=1; x='a[$(a)]'`, `IFS=:; n=ax; read -r$n <<<'a[$(a)]'`, `IFS=:; read -r"$n" <<<'a[$(a)]'`, `declare $(echo -i x=1); x='a[$(a)]'`, `n='-v OPTIND'; printf $n %s 'a[$(a)]'`, `o=-i; n=x; declare "${o:=z}" "$n"; x='a[$(a)]'`, `declare "$k=$v" "$o" x; x='a[$(a)]'`,
		`builtin \declare -i x; x='a[$(a)]'`, `declare -i \x; x='a[$(a)]'`, `{declare,-i} x; x='a[$(a)]'`, `{,declare} -i x; x='a[$(a)]'`, `declar{e,} -i x; x='a[$(a)]'`, `read \OPTIND <<<'a[$(a)]'`, `{read,OPTIND} <<<'a[$(a)]'`, `x=OPTIND; \read $x <<<'a[$(a)]'`, `\printf -v OPTIND %s 'a[$(a)]'`, `printf -v \OPTIND %s 'a[$(a)]'`,
		`\export OPTIND='a[$(a)]'`, `export OPTIND\='a[$(a)]'`, `declare -i x; \export x='a[$(a)]'`, `declare -i x; declare "x="'a[$(a)]'`, `declare -i x; readonly "x="'a[$(a)]'`,
		`declare -ai x; read 'x[0]' <<<'a[$(a)]'`, `declare -ai x; read x[0] <<<'a[$(a)]'`, `read 'OPTIND[0]' <<<'a[$(a)]'`, `declare -ai x; printf -v 'x[0]' %s 'a[$(a)]'`, `printf -v 'OPTIND[0]' %s 'a[$(a)]'`,
		`read -t $t -p '[$x] ' line`, `read "$t" -p '[$x] ' line`, `read -t "$@" -p '[$x] ' line`, `read -pt "$t" '[$x]'`, `read -p -t "$t" '[$x]'`, `declare -x "$m" 'y=a[$(a)]'`,
	} {
		if got, err := bash.Commands(line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
			t.Errorf("%q: %v, %v, want ErrUnparsed", line, got, err)
		}
	}
	for _, line := range []string{
		`OPTIND=1`, `OPTIND="$1"`, `declare -i x=1`, `declare -i x; x="$y"`, `read -r x`, `printf '%s' "$x" 'a[$(a)]'`, `unset -$n x`, `OPTIND=1; echo 'a[$(a)]'`, `[ "$x" = 'a[$(a)]' ]`,
		`read $x`, `read "$x" <file`, `read "$x" <<<"$y"`, `printf -v "$x" %s "$y"`, `read -p "$p" x <<<'a[$(a)]'`, `eval "$d"; x='a[$(a)]'`,
		`echo read "$x" '[$y]'`, `grep read "$x" '[$y]'`, `echo printf -v "$x" '[$y]'`, `export "$k=$v"`, `local -n r=$1; x='a[$(a)]'`, `declare -i x=1 y=$z; echo 'a[$(a)]'`, `declare $'x=1'`, `SECONDS+='a[$(a)]'`,
		`read -t 1 -p "$USER@$HOSTNAME [\$SHELL]: " ans`, `read -t "${#a[@]}" -p '[$x] ' line`, `read -t "$(date +%s@!)" -p '[$x] ' line`, `read -p"$x: " -p '[$y] ' line`, `declare -r -i n; declare -r msg="[$y]"`, `local OPTIND msg="[$y]"`, `export OPTIND=1 msg='[$y]'`, `declare "$o"; x='[$y]'`, `declare -i REPLY; read -a arr <<<'[$y]'`, `read <<<'[$y]'`,
		`read -p'data: ' v <<<'a[$(a)]'`, `declare -i n; read -p"data $x" v <<<'[$y]'`, `declare x=$y; z='[$y]'`, `{x} y`, `{ls,-l} /`, `declare -- $n; x='[$y]'`, `declare -- $n; msg="[$y]"`, `declare "$o=1" "$n"; x='[$y]'`, `declare "$k=$v"; x='[$y]'`, `declare "$o=1" x; x='[$y]'`, `declare -- "$o" "$n"; msg="[$y]"`,
		`read -t "$t" -p 'continue [$USER]? ' ans`, `read -r -u "$fd" -p '[$x] ' line`, `read -d "$delim" -p '[$x] ' line`, `read -t"$t" -p '[$x] ' line`, `read -rt "$t" -p '[$x] ' line`, `echo typeset -i total; total='[$y]'`,
	} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v, want it read", line, err)
		}
	}
}

func TestCommandsRefusesAQuotedArrayValue(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`declare -a 'x=($(a))'`, `declare -A 'x=([$(a)]=1)'`, `typeset -a 'x=([k]=$(a))'`, `declare -a 'x+=($(a))'`,
		`declare -a x='($(a))'`, `declare -a "x=(\$(a))"`, `export -a 'x=($(a))'`, `readonly -A x='($(a))'`,
		`f() { local -a 'x=($(a))'; }`, `builtin declare -a x='($(a))'`, `command readonly -a 'x=($(a))'`,
		`x=(); declare x='($(a))'`, `x=(); typeset 'x=($(a))'`,
	} {
		if got, err := bash.Commands(line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
			t.Errorf("%q: %v, %v, want ErrUnparsed", line, got, err)
		}
	}
	for _, line := range []string{
		`x='($(a))'`, `export x='($(a))'`, `readonly 'x=($(a))'`, `declare -a x=("$y")`, `declare -a x="($y)"`,
		`declare -a 'x=(1 2)'`, `declare x='$(a)'`,
	} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v, want it read", line, err)
		}
	}
}

func TestCommandsRefusesACommentRightAfterAnOpeningParenthesis(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"x=$(#)$(a\n)", "echo \"$(#)$(a\n)\"", ": $(\\\n# c\n a)", ": $(# c\n a)",
	} {
		if got, err := bash.Commands(line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
			t.Errorf("%q: %v, %v, want ErrUnparsed", line, got, err)
		}
	}
	for _, line := range []string{": $( # c\n a)", ": $(\n# c\n a)", "echo ${#x} $((2#1)) \"$#\""} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v, want it read", line, err)
		}
	}
}
