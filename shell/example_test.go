package shell_test

import (
	"fmt"

	"github.com/birdtable/go-shell/shell"
)

// A setting that names a dialect is read with ParseDialect, and a refusal lists the names a person may use.
func ExampleParseDialect() {
	d, err := shell.ParseDialect("PowerShell")
	fmt.Println(d, err)
	line, _ := shell.Quote(d, []string{"echo", "it's"})
	fmt.Println(line)
	_, err = shell.ParseDialect("bash")
	fmt.Println(err)
	// Output:
	// powershell <nil>
	// echo 'it''s'
	// shell: unknown dialect "bash", want posix, powershell, cmd, windows or msys
}

func ExampleDialects() {
	for _, d := range shell.Dialects() {
		fmt.Println(d)
	}
	// Output:
	// posix
	// powershell
	// cmd
	// windows
	// msys
}

func Example() {
	argv := []string{"git", "commit", "-m", "don't panic"}
	// shell.Windows is one line for cmd and PowerShell alike.
	for _, d := range []shell.Dialect{shell.POSIX, shell.PowerShell, shell.Windows} {
		line, err := shell.Quote(d, argv)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("%-10s %s\n", d, line)
	}

	words, _ := shell.Split(shell.POSIX, `git commit -m 'don'\''t panic'`)
	fmt.Printf("%q\n", words)

	_, err := shell.Quote(shell.Cmd, []string{"echo", "100%"})
	fmt.Println(err)
	// Output:
	// posix      git commit -m 'don'\''t panic'
	// powershell git commit -m 'don''t panic'
	// windows    git commit -m "don't panic"
	// ["git" "commit" "-m" "don't panic"]
	// shell: argument 1 holds a character cmd expands inside any quoting
}
