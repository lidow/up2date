// Command up2date keeps the software on a Mac current, but upgrades a package only to a version that
// has been public for a number of working days: Homebrew formulae and casks, global npm packages and
// the global pip packages of the python.org Python.
package main

import (
	"os"

	"github.com/lidow/up2date/internal/app"
)

// version is set by the release build (-ldflags "-X main.version=1.2.3").
var version = "dev"

func main() {
	os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr, version))
}
