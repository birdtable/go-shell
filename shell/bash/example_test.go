package bash_test

import (
	"fmt"

	"github.com/birdtable/go-shell/shell/bash"
)

func ExampleCommands() {
	cmds, err := bash.Commands(`sudo -u ci sh -c 'go test ./... && rm -rf /tmp/x'`, bash.Limits{})
	if err != nil {
		fmt.Println(err) // treat a line it can't read as unsafe
		return
	}
	for _, c := range cmds {
		fmt.Println(c.Words)
	}
	// Output:
	// [go test ./...]
	// [rm -rf /tmp/x]
}
