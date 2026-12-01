// Package bestfit is a planted package of the row tools/bestfit: its code imports internal/bestfit
// alone of the module.
package bestfit

import (
	_ "github.com/birdtable/go-shell/internal/bestfit"
	_ "github.com/birdtable/go-shell/shell" // want layers-tools/bestfit
)
