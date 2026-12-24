package bash_test

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// stated is x as a row writes it: its value in quotes, or ? and the text as written.
func stated(x bash.Text) string {
	if v, known := x.Value(); known {
		return strconv.Quote(v)
	}
	return "?<" + x.Written + ">"
}

// summary is what Read answers for line but its commands: each assignment, with ^ for one before a
// command, each arithmetic text behind M:, and each option behind its state, S for shopt's and * for
// one a started shell is given.
func summary(t *testing.T, line string) string {
	t.Helper()
	got, err := bash.Read(line, bash.Limits{})
	if err != nil {
		t.Fatalf("Read(%q): %v", line, err)
	}
	var out []string
	for _, a := range got.Assignments {
		op := "="
		if a.Append {
			op = "+="
		}
		if a.Before {
			op = "^" + op
		}
		out = append(out, stated(a.Name)+op+stated(a.Value))
	}
	for _, a := range got.Arithmetic {
		out = append(out, "M:"+stated(a))
	}
	for _, o := range got.Options {
		tag := map[bash.State]string{bash.StateUnknown: "?", bash.StateOn: "+", bash.StateOff: "-"}[o.State]
		if o.Shopt {
			tag += "S"
		}
		if o.Start {
			tag += "*"
		}
		out = append(out, tag+stated(o.Name))
	}
	return strings.Join(out, " ")
}

// What it costs when this fails: a caller takes a value for a name that the line does not give it, or does
// not see that the name was set.
func TestReadGivesTheNamesALineAssigns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ line, want string }{
		{`a=b c='d e' f="g" h=$'\n' i= j=* k={1,2}`, `"a"="b" "c"="d e" "f"="g" "h"="\n" "i"="" "j"="*" "k"="{1,2}"`},
		{`a=$x b="x$(c)" d=$((1+2)) e=<(h) i=~/x j=p:~`, `"a"=?<$x> "b"=?<"x$(c)"> "d"=?<$((1+2))> "e"=?<<(h)> "i"=?<~/x> "j"=?<p:~> M:"1+2"`},
		{`a+=b; a=b cmd; env c=d cmd; sudo e=f cmd; env -S 'g=h cmd' x=y`, `"a"+="b" "a"^="b" "c"^="d" "e"^="f" "g"^="h"`},
		{`export a=b; declare b=c; typeset d=e; local f=g; readonly h=i; command export j=k; builtin declare l=m`, `"a"="b" "b"="c" "d"="e" "f"="g" "h"="i" "j"="k" "l"="m"`},
		{`export a="x y" b=* c=$d "e=f"; export g=h`, `"a"="x y" "b"="*" "c"=?<$d> "e"="f" "g"="h"`},
		{`export "$g"=h $i=j`, `?<"$g"=h>=?<"$g"=h> ?<$i=j>=?<$i=j>`},
		{`export a; declare $x; local b; unset c`, `?<$x>=?<$x>`},
		{`command export a=* b=~/c d=e`, `"a"=?<*> "b"=?<~/c> "d"="e"`},
		{`env a=* b=~ c="$d" cmd`, `"a"^=?<*> "b"^=?<~> "c"^=?<"$d">`},
		{`a=1; declare -i a; b=X; declare -l b; RANDOM=1; SECONDS=2; c=3`, `"a"=?<1> "b"=?<X> "RANDOM"=?<1> "SECONDS"=?<2> "c"="3"`},
		{`declare -n r=x; r=1; s=2`, `?<r>=?<x> ?<r>=?<1> "s"="2"`},
		{`a=1; declare $f b=2`, `"a"=?<1> ?<$f>=?<$f> "b"=?<2>`},
		{`a=1; eval 'declare -u a'`, `"a"=?<1>`},
		{`a=(x y); a[1]=z; for i in x "y z"; do :; done; select s in $q; do :; done; for n; do :; done`, `"a"=?<(x y)> "a"=?<z> "i"=?<x "y z"> "s"=?<$q> "REPLY"=?<> "n"=?<>`},
		{`: ${a:=x} ${b=$y} ${c:-z} ${!d:=e}`, `"a"=?<x> "b"=?<$y> ?<d>=?<e>`},
		{`read a b; read -a c; read; printf -v d x; getopts ab o; mapfile m; readarray; coproc p cat; coproc cat; exec {fd}>f; wait -p w`, `"a"=?<> "b"=?<> "c"=?<> "REPLY"=?<> "d"=?<> "o"=?<> "OPTARG"=?<> "OPTIND"=?<> "m"=?<> "MAPFILE"=?<> "COPROC"=?<> "COPROC_PID"=?<> "COPROC"=?<> "COPROC_PID"=?<> "fd"=?<> "w"=?<>`},
		{`coproc q { cat; }`, `"q"=?<> "q_PID"=?<>`},
		{`getopts "$@"; getopts $spec; printf $x`, `?<>=?<> ?<>=?<> ?<>=?<>`},
		{`getopts "$spec"; printf "$x"; printf '%s' "$x"`, ``},
		{`read $x; printf "$f" a`, `?<>=?<> ?<$x>=?<> ?<>=?<>`},
		{`eval 'a=1'; sh -c 'b=2'; sh -c "c=$x"; trap 'd=3' EXIT; bash <<< 'e=4'`, `"a"="1" "b"="2" "c"=?<$x> "d"="3" "e"="4"`},
		{`zsh -c 'a=1'; bash -c 'zsh -c c=2; d=3'`, `?<a>=?<1> ?<c>=?<2> "d"="3"`},
		{`x=1 y=$x eval 'z=2'`, `"x"^="1" "y"^=?<$x> "z"="2"`},
		{`export a={1,2}; declare b=x{1..3}; k={1,2}; export c=[a-z]*; declare d={1,"2"}`, `"a"=?<{1,2}> "b"=?<x{1..3}> "k"="{1,2}" "c"="[a-z]*" "d"=?<{1,"2"}>`},
		{`env a+=b c; env 'a[1]=x' c`, `"a+"^="b" "a[1]"^="x"`},
		{`BASH_COMMAND=1; DIRSTACK=1; _=1; BASH_SUBSHELL=1; BASH_ARGC=1`, `"BASH_COMMAND"=?<1> "DIRSTACK"=?<1> "_"=?<1> "BASH_SUBSHELL"=?<1> "BASH_ARGC"=?<1>`},
		{`BASH_ARGV=1; BASH_LINENO=1; BASH_SOURCE=1; BASH_MONOSECONDS=1`, `"BASH_ARGV"=?<1> "BASH_LINENO"=?<1> "BASH_SOURCE"=?<1> "BASH_MONOSECONDS"=?<1>`},
		{`declare -a "a=(x y)"; declare -a a='(x y)'; declare "b=(p q)"; command declare "c=(r)"; local d="(s)"`, `"a"=?<"a=(x y)"> "a"=?<'(x y)'> "b"=?<"b=(p q)"> "c"=?<"c=(r)"> "d"=?<"(s)">`},
		{`export "a=(x y)"; b="(p q)"; export -a "c=(x)"; readonly d="(y)"`, `"a"="(x y)" "b"="(p q)" "c"=?<"c=(x)"> "d"="(y)"`},
		{`getopts $x o -a`, `?<>=?<> ?<o>=?<> "OPTARG"=?<> "OPTIND"=?<>`},
		{`exec {fd}>&-; exec {fd}<&-; exec {g}>&"-"; exec {h}>&3-; exec {i}>f`, `"h"=?<> "i"=?<>`},
		{`env a[bc]=x cmd; env ~/x=1 cmd`, `?<a[bc]=x>^=?<a[bc]=x> ?<~/x=1>^=?<~/x=1>`},
	} {
		if got := summary(t, c.line); got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
		}
	}
	// An element of an array is written as it stands, and gives its array's name.
	for _, c := range []struct{ line, written, want string }{
		{`a[1]=x`, `a[1]`, `"a"=?<x>`},
		{`a[$i]=x`, `a[$i]`, `"a"=?<x>`},
		{`a[1]+=x`, `a[1]`, `"a"+=?<x>`},
		{`declare a[1]=x`, `a[1]`, `"a"=?<x>`},
		{`command declare a[1]+=x`, `a[1]`, `"a"+=?<x>`},
		{`: ${a[1]:=x}`, `a[1]`, `"a"=?<x>`},
	} {
		if got := summary(t, c.line); got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
		}
		if got, err := bash.Read(c.line, bash.Limits{}); err != nil || got.Assignments[0].Name.Written != c.written {
			t.Errorf("%q: %+v, %v, want the name written %s", c.line, got.Assignments, err, c.written)
		}
	}
}

// What it costs when this fails: a caller misses a name or a substitution that the shell reads, where it ends a
// substitution later than the first reading does.
func TestReadGivesWhatALaterEndShows(t *testing.T) {
	t.Parallel()
	// In the first reading what stands before v= is in quotes; with the second substitution ended at b) it is not.
	head := "false && x=\"$(\ncat <<'E'\n(q # )\nE\n)\"; y=\"$(\ncat <<'E'\n # ((\nE\n)\" ; : \"a) '\"' b) \"; "
	for _, c := range []struct{ tail, want string }{{`z=1`, `"z"="1"`}, {`((q++))`, `M:"q++"`}} {
		if got := summary(t, head+c.tail+"; v=\"' #\"\n"); !strings.Contains(got, c.want) {
			t.Errorf("%q: %s, want %s among them", c.tail, got, c.want)
		}
	}
	// A text of the later reading that spans where a substitution was cut out is the one the line has.
	line := strings.TrimSuffix(head, "\"; ") + "t\"; z=1; v=\"' #\"\n"
	got, err := bash.Read(line, bash.Limits{})
	if err != nil {
		t.Fatalf("Read(%q): %v", line, err)
	}
	spans := false
	for _, a := range got.Assignments {
		spans = spans || strings.HasSuffix(a.Value.Written, `b) t"`)
		if !strings.Contains(line, a.Value.Written) {
			t.Errorf("%q: the line does not write %q", line, a.Value.Written)
		}
	}
	if !spans {
		t.Errorf("%q: %+v, want the value that ends at b) t", line, got.Assignments)
	}
}

// What it costs when this fails: a caller misses a substitution in arithmetic, or takes an option for off
// that the line switches on.
func TestReadGivesArithmeticAndOptions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ line, want string }{
		{`: $((1+2)) $[x]; ((x++)); for ((i=0;i<3;i++)); do :; done; let x+=1 "y=2"; command let z=1`, `M:"1+2" M:"x" M:"x++" M:"i=0" M:"i<3" M:"i++" M:"x+=1" M:?<"y=2"> M:"z=1"`},
		{`: ${v:1:2} ${v:$o} $(( $((1)) + 1 ))`, `M:"1" M:"2" M:?<$o> M:?<$((1)) + 1> M:"1"`},
		{`zsh -c '((b)); set -x'`, `M:?<b> ??<-x>`},
		{`set -x; set +x; set -euo pipefail; set -`, `+"x" -"x" +"e" +"u" +"pipefail" -"x" -"v"`},
		{`set -- -x; set a -x; set -o`, ``},
		{`set $X; set -x $Y; set -o "$n"; bash -o $m`, `??<$X> +"x" ??<$Y> ??<"$n"> ?*?<$m>`},
		{`shopt -s a b; shopt -u c; shopt -so errexit; shopt -p d`, `+S"a" +S"b" -S"c" +"errexit"`},
		{`shopt $f n; shopt -s $x; shopt $y`, `?S"n" +S?<$x> ?S?<$y>`},
		{`bash -o pipefail -c :; sh -eu; bash +O extglob -c 'set -e'`, `+*"pipefail" +*"e" +*"u" -S*"extglob" +"e"`},
		{`bash $OPTS; bash --rcfile f -x s.sh -y`, `?*?<$OPTS> +*"x"`},
		{`let x={3,4}; let x=~0; let x=2*3; command let y=a?b:c; let w=a[0]; let z=1; : $((2*3)); ((q=~1))`, `M:?<x={3,4}> M:?<x=~0> M:?<x=2*3> M:?<y=a?b:c> M:?<w=a[0]> M:"z=1" M:"2*3" M:"q=~1"`},
		{`bash -norc -login -noprofile -noediting -posix -c :; bash -rcfile f -x s`, `+*"x"`},
		{`bash -x -norc s; bash +norc s`, `+*"x" +*"n" +*"s" +*"r" -*"n" -*"s" -*"r"`},
		{`shopt -s -u a; shopt -su b; shopt -o $y`, `?S"a" ?S"b" ??<$y>`},
		{`sh -norc -c :; sh -posix errexit -c :; bash -protected -wordexp -c :`, ``},
		{`zsh -O -c :; dash -o errexit -c :; bash + -x s`, `?*?<-O> +*"errexit" +*"x"`},
		{`set + -x; bash --rcfile $f -f s`, `+"x" ?*?<$f> +*"f"`},
	} {
		if got := summary(t, c.line); got != c.want {
			t.Errorf("%q: %s, want %s", c.line, got, c.want)
		}
	}
}

// What it costs when this fails: a caller takes a text the shell makes for an empty one.
func TestReadGivesNoEmptyValueForATextThatIsNotKnown(t *testing.T) {
	t.Parallel()
	got, err := bash.Read("a=$x b=; : $(($y)); set $z", bash.Limits{})
	if err != nil || len(got.Assignments) != 2 || len(got.Arithmetic) != 1 || len(got.Options) != 1 {
		t.Fatalf("Read: %+v, %v", got, err)
	}
	for _, x := range []bash.Text{got.Assignments[0].Value, got.Arithmetic[0], got.Options[0].Name} {
		if v, known := x.Value(); known || v != "" {
			t.Errorf("%q: %q, %t, want not known", x.Written, v, known)
		}
	}
	if v, known := got.Assignments[1].Value.Value(); !known || v != "" {
		t.Errorf("b=: %q, %t, want known and empty", v, known)
	}
}

// What it costs when this fails: a guard that moves to Read passes a line that Commands holds.
func TestReadRefusesAndRunsWhatCommandsDoes(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"a=b git push", "x=1; eval 'git push'", "a=1\r\nb=2; git push", "if", `a=$((\$x))`, "sudo -Z git push",
		"sh --help -c :", "sh -rcfile f -c :", "zsh -oerrexit -c :", "dash -O x -c :",
	} {
		cmds, refused := bash.Commands(line, bash.Limits{})
		got, err := bash.Read(line, bash.Limits{})
		if !reflect.DeepEqual(cmds, got.Commands) || errors.Is(refused, bash.ErrUnparsed) != errors.Is(err, bash.ErrUnparsed) {
			t.Errorf("%q: Read %+v, %v; Commands %+v, %v", line, got.Commands, err, cmds, refused)
		}
	}
}
