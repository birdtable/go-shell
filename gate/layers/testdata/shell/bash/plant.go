// Package bash is a planted package of the row shell/bash: its code imports nothing of the module, and
// nothing past the standard library but mvdan's syntax and expand.
package bash

import (
	_ "github.com/birdtable/go-shell/shell" // want layers-shell/bash
	_ "mvdan.cc/sh/v3/expand"
	_ "mvdan.cc/sh/v3/pattern" // want layers-shell/bash
	_ "mvdan.cc/sh/v3/syntax"
)
