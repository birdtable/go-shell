package bash_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell/bash"
)

// message is a commit whose message is body, given by a here-document in a substitution.
func message(body string) string {
	return `git commit -m "$(cat <<'EOF'` + "\n" + body + "\nEOF\n)\""
}

// committed is what message(body) reads as.
func committed(body string) []string {
	return []string{"git|commit|-m|$(cat <<'EOF'\n" + body + "\nEOF\n)", "cat"}
}

// substituted is a script whose substitution holds a here-document of body, followed by after.
func substituted(body, after string) string {
	return "x=$(cat <<'E'\n" + body + "\nE\n)\n" + after
}

// What it costs when this fails: a command runs that the caller's guard never sees.
func TestCommandsRefusesASubstitutionWhoseEndACountPutsElsewhere(t *testing.T) {
	t.Parallel()
	const echo = "\necho RAN"
	const after = "echo \"x=<$x>\"\n"
	for _, c := range []struct{ name, line string }{
		{"a ) alone", substituted("1) zz"+echo, after)},
		{"the later end of a second substitution", "false && x=\"$(\ncat <<'E'\n(q # )\nE\n)\"; y=\"$(\ncat <<'E'\n # ((\nE\n)\" ; : \"a) '\"' b) \"; echo RAN >&2; : \"' #\"\n"},
		{"the same on two lines", "false && x=\"$(\ncat <<'E'\n(q # )\nE\n)\"\ny=\"$(\ncat <<'E'\n # ((\nE\n)\" ; : \"a) '\"' b) \"; echo RAN >&2; : \"' #\"\n"},
		{"two counts that close a quoted substitution later at two places", "x=\"$(\ncat <<'E'\n # (\n(\nE\n)\" ; : \"a) '\"' b) \"; echo RAN >&2; : \"' #\"\n"},
		{"a case pattern", substituted("case z in z) ;; esac"+echo, after)},
		{"an unquoted end word", "x=$(cat <<E\n1) zz\necho RAN\nE\n)\n"},
		{"the substitution in quotes", "x=\"$(cat <<'E'\n1) zz\necho RAN\nE\n)\"\n"},
		{"a process substitution", "cat <(cat <<'E'\n1) zz\necho RAN\nE\n)\n"},
		{"a ( after the )", substituted("1) zz ("+echo, after)},
		{"a ( in quotes", substituted("'(' zz )"+echo, after)},
		{"a ( after a backslash", substituted(`\( zz )`+echo, after)},
		{"a quote after the )", "x=\"$(cat <<'E'\n1) \" ; echo RAN ; : \"\necho RAN\nE\n)\"\n"},
		{"a quote closed in a later comment", substituted("it's zz", ": ' ) ; echo RAN #'\n")},
		{"closed on the opening line", "x=$(cat <<E)\necho RAN\nE\n"},
		{"a process substitution closed on the line", "cat <(cat <<E)\necho RAN\nE\n"},
		{"a word's substitution closed on the line", "echo $(cat <<E)\necho RAN\nE\n"},
		{"in quotes, closed on the line", "x=\"$(cat <<E)\"\necho RAN\nE\n"},
		{"closed on the line, then a letter", "x=$(cat <<E)E\necho RAN\nE\n"},
		{"a quoted end word, closed on the line", "x=$(cat <<'E')\necho RAN\nE\n"},
		{"a subshell around it", "(x=$(cat <<'E'\n( zz\nE\n)\necho RAN)\n"},
		{"a later case pattern", substituted("( zz", "case a in a)\necho RAN\n;; esac\n")},
		{"a later here-document", substituted("( zz", "cat <<'F'\n)\necho RAN\nF\n")},
		{"a stray ) later", substituted("( zz", "echo RAN )\n")},
		{"a later comment with a quote", substituted("it's zz", "# ' ) ; echo RAN\n")},
		{"a later string with a quote", substituted("it's zz", ": \"' ) ; echo RAN #\"\n")},
		{"a later quoted double quote", substituted(`say "zz`, `: '" ) ; echo RAN #'`+"\n")},
		{"a quote closed in a later document", substituted("it's zz", "cat <<'F'\n' ) ; echo RAN\nF\n")},
		{"a quote closed in a later document's comment", "x=\"$(cat <<'E'\nit's zz\nE\n)\"\n# ' )\" ; echo RAN\n"},
		{"a backquote closed later", substituted("a ` zz", "# ` ) ; echo RAN\n")},
		{"a comment's sign in a quoted substitution", "x=\"$(: <<'E'\n# )\"\necho RAN\nE\n)\"\n"},
		{"a comment right after the opening", "x=$(# (\n: <<'E'\n)\necho RAN\nE\n)\n"},
		{"a comment that ends in two backslashes", "x=$(: <<'E'\n# \\\\\n(\n) ; echo RAN\nE\n)\n"},
		{"a $[ in quotes", "x=$(: <<'E'\n\"$[ \" '\"] \" ) #'\necho RAN\nE\n)\n"},
		{"a document in a body's substitution", ": <<F\n$(: <<'E'\n$'a\\' ) $(echo RAN >&2) '\nE\n)\nF\n"},
		{"a } in a document in an expansion", ": ${x:-$(: <<'E'\n}\necho RAN\nE\n)}\n"},
		{"a } in a document in a quoted expansion", ": \"${x:-$(: <<'E'\n}\"\necho RAN\nE\n)}\"\n"},
		{"a ] in a document in $[", ": $[1+$(: <<'E'\n]\necho RAN\nE\necho 1)]\n"},
		{"a comment's sign after the opening in a body", ": <<F\n$(# ) $(echo RAN >&2)\n: <<'E'\nx\nE\n)\nF\n"},
		{"a [ in $[ in quotes", "x=$(: <<'E'\n\"$[ [ ] \" '\"] \" ) #'\necho RAN\nE\n)\n"},
		{"a comment's sign after the opening, then a substitution", "x=$(# ) $(echo RAN >&2)\n: <<'E'\nx\nE\n)\n"},
		{"a $' in a document in a quoted expansion", ": \"${y:-$(: <<'E'\n$')(\\\n #$(echo RAN >&2)$'\nE\n)}\"\n"},
		{"a comment in a document in a process substitution", ": <(\n: <<'E'\n #)$(echo RAN >&2)\nE\n)\n"},
		{"a $ cut by a joined line in a document", "x=$(: <<'E'\n$\\\n'a\\' ( ' ) #'\necho RAN\n)\nE\n)\n"},
		{"a substitution in an arithmetic command", "(( $(: <<'E' # ) ))\necho RAN\nE\n) ))\n"},
		{"a substitution in the head of a for loop", "for (( i=$(: <<'E' # ); i<0; i++ )); do :; done\necho RAN\nE\n)0; i<0; i++ )); do :; done\n"},
		{"a substitution in a subscript", "a[$(: <<'E'\n]=1\necho RAN\nE\n)]=2\n"},
		{"a comment in a substitution in a subscript", "a[$(: <<'E' # ]=1\necho RAN\nE\n)]=2\n"},
		{"a substitution in $[…]", ": $[1+$(: <<'E' # ]\necho RAN\nE\necho 1)]\n"},
		{"a substitution in a quoted $[…]", ": \"$[1+$(: <<'E' # ]\necho RAN\nE\necho 1)]\"\n"},
		{"a joined line with a # in a quoted substitution", "x=\"$(\n: <<'E'\n#'\\\n)' $(echo RAN >&2)\nE\n)\"\n"},
		{"a comment in a document in a quoted substitution", "x=\"$(\n: <<'E'\n #'a\n\n)'$(echo RAN >&2)\\\nE\n)\"\n"},
		{"a bracket in such a comment", "x=\"$(\n: <<'E'\n #${(]}\n)$(echo RAN >&2)\nE\n)\"\n"},
		{"a quote, then a quoted )", message("it's done") + " && echo 'a)'"},
		{"more further readings than are made", strings.Repeat(message("it's")+" && ", 39) + message("it's")},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}

// What it costs when this fails: a short line holds the caller's guard for a time that grows with the
// square of its length.
func TestCommandsRefusesCountsThatReadTooMuch(t *testing.T) {
	t.Parallel()
	// Each count of these runs to the end of the text and finds no close.
	refused(t, strings.Repeat(substituted("( zz", ""), 40))
}

// What it costs when this fails: an ordinary command is refused, or one of its commands is not given.
func TestCommandsReadsASubstitutionThatEndsWhereItIsRead(t *testing.T) {
	t.Parallel()
	const echo = "\necho RAN"
	const after = "echo \"x=<$x>\"\n"
	plain := []string{"cat", "echo|x=<$x>"}
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"a ) in a later expansion", substituted("( zz", ": ${y%)}"+echo+"\n"), []string{"cat", ":|${y%)}", "echo|RAN"}},
		{"a quote in an inner comment", "x=$(: $(: # '\n)\n: <<E\n') )\necho RAN\nE\n)\n", []string{":|$(: # '\n)", ":", ":"}},
		{"a ( in an expansion in the lines", "x=$(: <<'E'\n${y%(}\n)\necho RAN\nE\n)\n", []string{":"}},
		{"a command word", ": $(cat <<'E'\nx\nE\n)\n", []string{":|$(cat <<'E'\nx\nE\n)", "cat"}},
		{"a redirection target", ": <$(cat <<'E'\nx\nE\n)\n", []string{":", "cat"}},
		{"a here-string", ": <<<$(cat <<'E'\nx\nE\n)\n", []string{":", "cat"}},
		{"a substitution in a substitution", ": $(: $(cat <<'E'\nx\nE\n))\n", []string{":|$(: $(cat <<'E'\nx\nE\n))", ":|$(cat <<'E'\nx\nE\n)", "cat"}},
		{"a process substitution", ": <(cat <<'E'\nx\nE\n)\n", []string{":|<(cat <<'E'\nx\nE\n)", "cat"}},
		{"the body of a here-document", ": <<F\n$(cat <<'E'\nx\nE\n)\nF\n", []string{":", "cat"}},
		{"an arithmetic expansion", ": $(($(cat <<'E'\nx\nE\n)))\n", []string{":|$(($(cat <<'E'\nx\nE\n)))", "cat"}},
		{"the elements of an array", "a=($(cat <<'E'\nx\nE\n))\n", []string{"cat"}},
		{"a test", "[[ $(cat <<'E'\nx\nE\n) ]]\n", []string{"cat"}},
		{"a case word", "case $(cat <<'E'\nx\nE\n) in *) :;; esac\n", []string{"cat", ":"}},
		{"a case pattern", "case x in $(cat <<'E'\nx\nE\n)) :;; esac\n", []string{"cat", ":"}},
		{"a declaration", "export x=$(cat <<'E'\nx\nE\n)\n", []string{"export|x=$(cat <<'E'\nx\nE\n)", "cat"}},
		{"the commands that hold commands", "f() { if :; then (for i in 1; do until :; do : | x=$(cat <<'E'\nx\nE\n); done; done); fi; }\n", []string{":", ":", ":", "cat"}},
		{"a command over two lines in a quoted substitution", ": \"$(cat <<'E'\nfix #1\necho a \\\n  b\nE\n)\"\n", []string{":|$(cat <<'E'\nfix #1\necho a \\\n  b\nE\n)", "cat"}},
		{"balanced parentheses", substituted("(b) zz"+echo, after), plain},
		{"a ) in single quotes", substituted("zz ')' zz"+echo, after), plain},
		{"a ) in double quotes", substituted(`zz ")" zz`+echo, after), plain},
		{"a ) after a quote left open", substituted("it's 1) zz"+echo, after), plain},
		{"a ) after a backslash", substituted(`zz \) zz`+echo, after), plain},
		{"a ) in a comment", substituted("zz # ) zz"+echo, after), plain},
		{"a ( in a comment", substituted("# ( zz )"+echo, after), plain},
		{"parentheses over two lines", substituted("(a\nb) zz"+echo, after), plain},
		{"an apostrophe", substituted("it's zz"+echo, after), plain},
		{"an apostrophe in a quoted substitution", "x=\"$(cat <<'E'\nit's zz\necho RAN\nE\n)\"\n" + after, plain},
		{"a double quote left open", substituted(`say "zz`+echo, after), plain},
		{"a ( left open", substituted("( zz"+echo, after), plain},
		{"balanced, the substitution in quotes", "x=\"$(cat <<'E'\n(b) zz\necho RAN\nE\n)\"\n" + after, plain},
		{"a later document after a quoted substitution", "x=\"$(cat <<'E'\n( zz\nE\n)\"\ncat <<'F'\n)\"\necho RAN\nF\n", []string{"cat", "cat"}},
		{"a later single-quoted )", substituted("( zz", ": ' ) ; echo RAN '\n"), []string{"cat", ":| ) ; echo RAN "}},
		{"a later double-quoted )", substituted("( zz", `: " ) ; echo RAN "`+"\n"), []string{"cat", ":| ) ; echo RAN "}},
		{"a later comment", substituted("( zz", "# ) ; echo RAN\n"), []string{"cat"}},
		{"a command before and after", "echo BEFORE\n" + substituted("it's zz", "echo AFTER\n"), []string{"echo|BEFORE", "cat", "echo|AFTER"}},
		{"commands on the same line", "echo BEFORE; x=$(cat <<'E'\nit's zz\nE\n); echo AFTER\n", []string{"echo|BEFORE", "cat", "echo|AFTER"}},
		{"a backquote left open", substituted("a ` zz", "echo AFTER\n"), []string{"cat", "echo|AFTER"}},
		{"a ) in backquotes", substituted("zz `)` zz"+echo, ""), []string{"cat"}},
		{"an expansion left open", substituted("${ zz", "echo AFTER\n"), []string{"cat", "echo|AFTER"}},
		{"a ) in a $'…' string", substituted(`$'a\' ) zz'`+echo, ""), []string{"cat"}},
		{"a message with parentheses", message("fix (a) and (b)"), committed("fix (a) and (b)")},
		{"a message with an apostrophe", message("it's done"), committed("it's done")},
		{"a message with a quoted word", message(`the "new" one`), committed(`the "new" one`)},
		{"a message with a list", message("a list (a)\n(b) too"), committed("a list (a)\n(b) too")},
		{"two messages", message("one") + " && " + message("two"), slices.Concat(committed("one"), committed("two"))},
		{"a message and a body that each close an issue", message("one (closes #12)") + ` && gh pr create --body "$(cat <<'EOF'` + "\ntwo (closes #13)\nEOF\n)\"",
			append(committed("one (closes #12)"), "gh|pr|create|--body|$(cat <<'EOF'\ntwo (closes #13)\nEOF\n)", "cat")},
		{"two messages with an apostrophe each", message("it's done") + " && " + message("that's all"),
			slices.Concat(committed("it's done"), committed("that's all"))},
		{"two with parentheses too", message("it's (a) done") + "\n" + message("that's (b) all"),
			slices.Concat(committed("it's (a) done"), committed("that's (b) all"))},
		{"three with an apostrophe each", message("it's one") + " && " + message("it's two") + " && " + message("it's three"),
			slices.Concat(committed("it's one"), committed("it's two"), committed("it's three"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := read(t, c.line, bash.Limits{}); !slices.Equal(got, c.want) {
				t.Errorf("%q:\n got %q\nwant %q", c.line, got, c.want)
			}
		})
	}
}

// What it costs when this fails: the body a shell is given holds another command than the one read.
func TestCommandsRefusesASubstitutionThatABodyChanges(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"a tab before an inner end word", "cat <<-E\n$(cat <<X\n\tX\necho RAN\n: <<X\nX\n)\nE\n"},
		{"a joined line before an inner end word", "cat <<E\n$(cat <<'X'\na\\\nX\n: '\nX\necho RAN\n# '\n)\nE\n"},
		{"a joined word", "cat <<E\n$(echo 'pu\\\nsh')\nE\n"},
		{"a joined word in backquotes", "cat <<E\n`echo 'pu\\\nsh'`\nE\n"},
		{"a joined word in an expansion", "cat <<E\n${x:-'pu\\\nsh'}\nE\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}

// What it costs when this fails: a body with an ordinary substitution in it is refused.
func TestCommandsReadsASubstitutionInABody(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		want       []string
	}{
		{"on one line", "cat <<E\n$(date)\n`make`\nE\n", []string{"cat", "date", "make"}},
		{"over two lines", "cat <<E\n$(date\nmake)\nE\n", []string{"cat", "date", "make"}},
		{"over two lines under <<-", "cat <<-E\n\t$(date\nmake)\n\tE\n", []string{"cat", "date", "make"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := read(t, c.line, bash.Limits{}); !slices.Equal(got, c.want) {
				t.Errorf("%q: got %q, want %q", c.line, got, c.want)
			}
		})
	}
}

func TestCommandsRefusesACommandInSingleQuotesInAQuotedExpansion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"a command in quotes in a quoted default", ": \"${y:-'$(echo RAN >&2)'}\"\n"},
		{"the same with -", ": \"${y-'$(echo RAN >&2)'}\"\n"},
		{"the same with +", "y=1; : \"${y+'$(echo RAN >&2)'}\"\n"},
		{"the same with #", "y=1; : \"${y#'$(echo RAN >&2)'}\"\n"},
		{"the same in the lines of a here-document", ": <<F\n${y-'$(echo RAN >&2)'}\nF\n"},
		{"the same with the $ cut from the ( by a joined line", ": \"${y-'$\\\n(echo RAN >&2)'}\"\n"},
		{"a command in quotes in the offset of a part", "x=abc; : ${x:'$(echo RAN >&2)'}\n"},
		{"the same in the length", "x=abc; : ${x:0:'$(echo RAN >&2)'}\n"},
		{"a command behind an escape in $'…' in a quoted default", ": \"${y:-$'\\x24(echo RAN >&2)'}\"\n"},
		{"the same in arithmetic", ": $(( ${y-'$(echo RAN >&2)'} ))\n"},
		{"a command in quotes right in $((…))", ": $(( '$(echo RAN >&2)' ))\n"},
		{"the same in backquotes", ": $(( '`echo RAN >&2`' ))\n"},
		{"the same in $[…]", ": $['$(echo RAN >&2)']\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got, err := bash.Commands(c.line, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
				t.Errorf("%q: %v, %v, want ErrUnparsed", c.line, got, err)
			}
		})
	}
	for _, word := range []string{"${x:-'a b'}", "${x:-'$5'}", "${x:-'foo$'}", "${x:-'$y'}"} {
		line := ": \"" + word + "\"\n"
		got, err := bash.Commands(line, bash.Limits{})
		if err != nil || len(got) != 1 || !slices.Equal(got[0].Words, []string{":", word}) || got[0].Literal {
			t.Errorf("%q: %v, %v, want the word, not as fixed text", line, got, err)
		}
	}
}

func TestCommandsRefusesAQuotedDollarOrBackquoteInArithmeticOrASubscript(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"a command in quotes in the subscript of an element", "a=(['$(echo RAN >&2)']=1)\n"},
		{"the same in backquotes", "a=(['`echo RAN >&2`']=1)\n"},
		{"the same with the $ escaped in \"…\"", "a=([\"\\$(echo RAN >&2)\"]=1)\n"},
		{"the same with no quotes", "a=([\\$\\(echo\\ RAN\\ \\>\\&2\\)]=1)\n"},
		{"the same behind an escape in $'…'", "a=([$'\\x24(echo RAN >&2)']=1)\n"},
		{"the $ cut from the ( by the quotes", "a=(['$''(echo RAN >&2)']=1)\n"},
		{"after an operator", "declare -a a+=([x-'$(echo RAN >&2)']=1)\n"},
		{"an escaped $ in a subscript in arithmetic", ": $(( a[\"\\$(echo RAN >&2)\"] ))\n"},
		{"the same in the offset of a part", "x=1; : ${x:a[\"\\$(echo RAN >&2)\"]}\n"},
		{"the same in the subscript of an assignment", "a[\"\\$(echo RAN >&2)\"]=1\n"},
		{"the same right in $((…))", ": $(( \"\\$(echo RAN >&2)\" ))\n"},
		{"a command in quotes in ((…))", "(( '$(echo RAN >&2)' ))\n"},
		{"the same in a for ((…))", "for (( '$(echo RAN >&2)'; 0; )); do :; done\n"},
		{"the $ cut from the ( by the quotes in $((…))", ": $(( '$''(echo RAN >&2)' ))\n"},
		{"in the subscript of a parameter", ": ${a[\"\\$(echo RAN >&2)\"]}\n"},
		{"in the length of a part", "x=abc; : ${x:0:\"\\$(echo RAN >&2)\"}\n"},
		{"in the condition of a for ((…))", "for ((;'$(echo RAN >&2)';)); do break; done\n"},
		{"in the step of a for ((…))", "for ((i=0;i<1;i++,'$(echo RAN >&2)')); do :; done\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
	for _, line := range []string{"a=([$i]=1 [${j}]=2 [$$]=3 [$(echo 4)]=4 ['k']=5)\n", "(( x = $(echo 1) + ${#s} + $$ + 10#$y )); for ((i=0; i<$n; i++)); do :; done\n", ": ${m[$k]} ${m[\"$k\"]} $((m[$k] + 1))\n"} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestCommandsRefusesACommentRightAfterAQuotedPartOrASubstitution(t *testing.T) {
	t.Parallel()
	const hidden = "#$(echo RAN >&2)\n)\n"
	for _, c := range []struct{ name, line string }{
		{"after '…'", "x=$(''" + hidden},
		{"after \"…\"", "x=$(\"a\"" + hidden},
		{"after backquotes", "x=$(``" + hidden},
		{"after $()", "x=$($()" + hidden},
		{"after ${…}", "x=$(${x}" + hidden},
		{"after $((…))", "x=$($((1))" + hidden},
		{"after a joined line", "x=$(''\\\n" + hidden},
		{"in a subshell", "(''" + hidden},
		{"after a joined line after $x", "x=$($x\\\n" + hidden},
		{"after a joined line after $#", "x=$($#\\\n" + hidden},
		{"after the = of an element", "a=([0]=" + hidden},
		{"after the = of a later element", "a=(x [1]=" + hidden},
		{"after the = of an element of a+=(…)", "a+=([0]=" + hidden},
		{"after the = of an element of declare -a", "declare -a a=([0]=" + hidden},
		{"after the = of an element and a joined line", "a=([0]=\\\n" + hidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
	for _, line := range []string{"x=$('' # note\n)\n", "x=$(: ;# note\n)\n", "(:)# note\n", "x=$(\n# note\n)\n", "a=([0]= # note\n)\n", "a=#b\n"} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestCommandsRefusesADollarQuotedCommandInASubstitution(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"in a quoted ${…}", ": \"${y:-$($'$(echo RAN >&2)'\n)}\"\n"},
		{"in a subshell there", ": \"${y:-$( (: $'$(echo RAN >&2)'\n) )}\"\n"},
		{"in the lines of a here-document", ": <<F\n$(: $'a\\' ) $(echo RAN >&2) ')\nF\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
	for _, line := range []string{"x=$(printf $'$(a)')\n", ": \"$(printf $'$(a)')\"\n", ": <<F\n$(printf $'a\\tb')\nF\n", ": \"${y:-$(printf $'\\n')}\"\n"} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestCommandsRefusesACommentThatMovesTheEndOfAQuotedSubstitution(t *testing.T) {
	t.Parallel()
	const earlier = "a $'\n: '\n\necho RAN >&2\n'\n)\"\n"
	for _, c := range []struct{ name, line string }{
		{"a ) on the line of a command", "x=\"$(: #)\"" + earlier},
		{"a ) on its own line", "x=\"$(:\n#)\"" + earlier},
		{"a ) after a joined line", "x=\"$(: \\\n#)\"" + earlier},
		{"a ( too many", "x=\"$(: # ((\n)\" ; : \"a) '\"' b) \"; echo RAN >&2; : \"' #\"\n"},
		{"a # right after the opening", "\"$(#)$(echo RAN >&2\n)\"\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
	for _, line := range []string{"x=$(: # 1)\n)\n", "x=\"$(: # (one) \n)\"\n", "x=\"$(\n# a note\necho RAN\n)\"\n", ": \"a\" # 1)\n"} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestCommandsRefusesACommentThatMovesTheEndAfterAnOperator(t *testing.T) {
	t.Parallel()
	const moved = "#)$(echo RAN >&2\n)\n"
	for _, c := range []struct{ name, line string }{
		{"after ;", "x=$(:;" + moved},
		{"after &", "x=$(:&" + moved},
		{"after &&", "x=$(:&&" + moved},
		{"after |", "x=$(:|" + moved},
		{"after ||", "x=$(:||" + moved},
		{"after |&", "x=$(:|&" + moved},
		{"after )", "x=$( (:)" + moved},
		{"after ; and a joined line", "x=$(:;\\\n" + moved},
		{"after the opening of <(", ": <(" + moved},
		{"after the opening of >(", ": >(" + moved},
		{"after ; and a blank in <(", ": <(:; " + moved},
		{"on its own line in >(", ": >(\n" + moved},
		{"after a blank in <(", "cat <(: # ) $(echo RAN >&2)\n)\n"},
		{"after a blank in >(", "echo hi > >(cat # )$(echo RAN >&2)\n)\n"},
		{"after two blanks in <(", "while read l; do :; done < <(echo a  # see 1) $(echo RAN >&2)\n)\n"},
		{"in <( in $(", "x=$(cat <(: # ) $(echo RAN >&2)\n))\n"},
		{"in >( in $(", "x=$(echo hi > >(cat # )$(echo RAN >&2)\n))\n"},
		{"in <( in a here-document", "cat <<F\n$(cat <(: # ) $(echo RAN >&2)\n))\nF\n"},
		{"in >( in a here-document", "cat <<F\n$(echo hi > >(cat # )$(echo RAN >&2)\n))\nF\n"},
		{"before backquotes in <(", "cat <(: # a)`echo RAN >&2`\n)\n"},
		{"where no shell runs it", "x=$(case a in a) :;;#) ; echo RAN >&2\n;; esac\n)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
	for _, line := range []string{"x=$(:;# (one)\n)\n", "x=$(:; # 1)\n)\n", "x=$(:\n# 1)\n)\n", ": <(: # (one)\n)\n", ": >(\n# a note\n:\n)\n"} {
		if _, err := bash.Commands(line, bash.Limits{}); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

// Ordinary texts that are refused, each beside the same text without what refuses it.
func TestCommandsRefusesSomeOrdinaryTexts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, refused, read string }{
		{
			"a shell line with a # that a backslash ends",
			"git commit -m \"$(cat <<'EOF'\nRun it:\n\n    make build # all \\\n      -v\nEOF\n)\"\n",
			"git commit -m \"$(cat <<'EOF'\nRun it:\n\n      -v\nEOF\n)\"\n",
		},
		{
			"the same in the body of a pull request",
			"gh pr create --title t --body \"$(cat <<'EOF'\n## Summary\n\n```sh\nmake all # everything \\\n  -v\n```\nEOF\n)\"\n",
			"gh pr create --title t --body \"$(cat <<'EOF'\n## Summary\n\n```sh\n  -v\n```\nEOF\n)\"\n",
		},
		{
			"a list numbered with )",
			"git commit -m \"$(cat <<'EOF'\nfix:\n\n1) first\nEOF\n)\"\n",
			"git commit -m \"$(cat <<'EOF'\nfix:\n\n1. first\nEOF\n)\"\n",
		},
		{
			"a ( after a # that is closed on the next line",
			"git commit -m \"$(cat <<'EOF'\ncloses #12 (the\nslow one)\nEOF\n)\"\n",
			"git commit -m \"$(cat <<'EOF'\ncloses 12 (the\nslow one)\nEOF\n)\"\n",
		},
		{
			"a smiley",
			"git commit -m \"$(cat <<'EOF'\nfix\n\ndone :)\nEOF\n)\"\n",
			"git commit -m \"$(cat <<'EOF'\nfix\n\ndone\nEOF\n)\"\n",
		},
		{
			"the same in a variable",
			"BODY=$(cat <<'EOF'\na) one\nEOF\n)\n",
			"BODY=$(cat <<'EOF'\none\nEOF\n)\n",
		},
		{
			"a quoted default that shows a command",
			": \"${MSG:-'run `make` first'}\"\n",
			": \"${MSG:-'run make first'}\"\n",
		},
		{
			"a trim of a quoted ${",
			": \"${v#'${'}\"\n",
			": \"${v#'{'}\"\n",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got, err := bash.Commands(c.refused, bash.Limits{}); !errors.Is(err, bash.ErrUnparsed) {
				t.Errorf("%q: %v, %v, want ErrUnparsed", c.refused, got, err)
			}
			if _, err := bash.Commands(c.read, bash.Limits{}); err != nil {
				t.Errorf("%q: %v", c.read, err)
			}
		})
	}
}

// What it costs when the first rows fail: an ordinary text is refused. Those above the table are read,
// and those in it are refused.
func TestCommandsPassesOverAQuotedPatternInArithmetic(t *testing.T) {
	t.Parallel()
	const run = "$(echo RAN >&2)"
	for _, op := range []string{"#", "##", "%", "%%", "/", "//"} {
		sum := func(p string) string { return ": $(( ${v" + op + p + "} ))\n" }
		if got := read(t, sum(run), bash.Limits{}); !slices.Contains(got, "echo|RAN") {
			t.Errorf("%q: %v, want echo RAN", sum(run), got)
		}
		for _, p := range []string{"'" + run + "'", `\$\(echo\ RAN\)`, `"\$(echo RAN >&2)"`} {
			read(t, sum(p), bash.Limits{})
		}
	}
	for _, line := range []string{
		"echo $(( ${price//\\$/} * 100 ))\n",
		": \"$(( ${v#'`'} ))\"\n",
		"a[${v//\\$/}]=1\n",
		": ${a[${v#'$'}]}\n",
		": \"${w:${v#'$(echo RAN >&2)'}}\"\n",
		": ${w:0:${v%'$(echo RAN >&2)'}}\n",
		": <<E\n$(( ${v#'$(echo RAN >&2)'} )) ${w:${v//\\$/}}\nE\n",
		": $(( ${v/x\\/\\$\\(echo\\ RAN\\)/} ))\n",
		": $(( ${v#'x/$(echo RAN >&2)'} ))\n",
		": $(( ${v#,'$(echo RAN >&2)'} ))\n",
		": ${w:${v#,'$(echo RAN >&2)'}}\n",
		"a[1,${v#'$(echo RAN >&2)'}]=1\n",
		"a[${v#'$(echo RAN >&2)'},1]=1\n",
	} {
		read(t, line, bash.Limits{})
	}
	for _, c := range []struct{ name, line string }{
		{"a replacement", ": $(( ${v/x/'$(echo RAN >&2)'} ))\n"},
		{"a default word", ": $(( ${u:-'$(echo RAN >&2)'} ))\n"},
		{"a default word in the pattern, in \"…\"", ": $(( ${v#\"${u:-'$(echo RAN >&2)'}\"} ))\n"},
		{"a quoted } in the pattern", ": $(( ${v#'}$(echo RAN >&2)'} ))\n"},
		{"an escaped } in the pattern", ": $(( ${v#\\}\\$} ))\n"},
		{"a $'…' in an offset in \"…\"", ": \"${w:${v#$'$(echo RAN >&2)'}}\"\n"},
		{"a $'…' in a subscript in \"…\"", ": \"${a[${v#$'$(echo RAN >&2)'}]}\"\n"},
		{"a pattern with another expansion in it", ": $(( ${v#${w}'$(echo RAN >&2)'} ))\n"},
		{"a pattern in a default word", ": $(( ${u:-${v#'$(echo RAN >&2)'}} ))\n"},
		{"arithmetic in a default word", ": \"${u:-$(( ${v#'$(echo RAN >&2)'} ))}\"\n"},
		{"((…))", "(( ${v#'$(echo RAN >&2)'} ))\n"},
		{"$[…]", ": $[ ${v#'$(echo RAN >&2)'} ]\n"},
		{"for ((…))", "for (( i=${v#'$(echo RAN >&2)'}; 0; )); do :; done\n"},
		{"the subscript of an element", "a=([${v//\\$/}]=1)\n"},
		{"$((…)) in ((…))", "(( $(( ${v//\\$/} )) ))\n"},
		{"a / in '…' in a pattern", ": $(( ${v/'x/$(echo RAN >&2)'/} ))\n"},
		{"a / in \"…\" in a pattern", "declare a[${v/\"x/\\$(echo RAN >&2)\"/}]=1\n"},
		{"a / in a pattern in a subscript", "a[${v//'x/$(echo RAN >&2)'/}]=1\n"},
		{"a / in a pattern in an offset", ": ${w:${v/'x/$(echo RAN >&2)'/}}\n"},
		{"a comma in a pattern in a subscript", "a[${v#',$(echo RAN >&2)'}]=1\n"},
		{"a quoted comma before the quoted text", ": ${a[${v%%',''$(echo RAN >&2)'''}]}\n"},
		{"an escaped comma", "a[${v//\\,'$(echo RAN >&2)'}]+=1\n"},
		{"a plain comma", "a[${v#,'$(echo RAN >&2)'}]=1\n"},
		{"a comma in $((…)) in a subscript", "a[$(( ${v#,'$(echo RAN >&2)'} ))]=1\n"},
		{"a comma in a subscript in $((…))", ": $(( a[${v#,'$(echo RAN >&2)'}] ))\n"},
		{"$[…] in a subscript of an assignment", "a[$[ ${v#'$(echo RAN >&2)'} ]]=1\n"},
		{"$[…] in a subscript of a parameter", ": ${a[$[ ${v#'$(echo RAN >&2)'} ]]}\n"},
		{"$[…] in an offset", ": ${w:$[ ${v#'$(echo RAN >&2)'} ]}\n"},
		{"$[…] in $((…))", ": $(( $[ ${v#'$(echo RAN >&2)'} ] ))\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			refused(t, c.line)
		})
	}
}

func TestCommandsRefusesAnExpansionAfterAQuotedSlash(t *testing.T) {
	t.Parallel()
	const run = "$(echo RAN >&2)"
	for _, op := range []string{"/", "//", "/#", "/%"} {
		for _, p := range []string{"'x/" + run + "'", `"x/\$(echo RAN >&2)"`, "$'x/" + run + "'"} {
			e := "${v" + op + p + "/}"
			for _, line := range []string{": " + e + "\n", ": \"" + e + "\"\n", "cat <<E\n" + e + "\nE\n"} {
				refused(t, line)
			}
		}
	}
	for _, line := range []string{
		"x=${v//'x/" + run + "'/}\n",
		": ${v/'x/`echo RAN >&2`'/}\n",
		": ${v/'x/'\\$\\(echo\\ RAN\\)/}\n",
		": ${v/'a/b'/'" + run + "'}\n",
		": ${v/'a/'b'" + run + "'/}\n",
		": ${v/${y:-'x/" + run + "'}/}\n",
		": ${v/$'x\\x2f" + run + "'/}\n",
		": ${v/$'\\u0041'/}\n",
	} {
		refused(t, line)
	}
	for _, line := range []string{
		": ${v/x\\/'" + run + "'/}\n",
		": ${v/'a/b'/c}\n",
		": ${v//'/'/\\\\}\n",
		": ${v//\"/\"/_}\n",
		": ${v//$'\\n'/ }\n",
		": ${v/'$x'/a/b}\n",
		": ${v/a/'x/" + run + "'}\n",
		": ${v/'a/b'/$x}\n",
		": ${v/'a/b'/\"$x\"}\n",
	} {
		read(t, line, bash.Limits{})
	}
}
