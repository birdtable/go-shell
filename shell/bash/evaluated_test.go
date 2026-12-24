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
		`declare -i x="a[$i]"`, `x='a[$(a)]'`, `declare x='a[$(a)]'`, `declare -i x; x='a[$(a)]'`,
		`unset 'a[1]'`, `unset "a[$i]"`, `unset -f name`, `unset -n name`, `unset -$n x`, `readonly 'a[$(a)]=1'`, `read -a 'a[$(a)]'`, `test 'a[$(a)]' -eq 1`,
		`read -p '[y/$n] ' x`, `printf -v x '[$y]'`, `[[ 'a[$(a)]' == x ]]`, `echo 'a[$(a)]'`, `getopts 'a[$]' name`,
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
