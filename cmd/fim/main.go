// Command fim is the FIM command-line entrypoint. Business logic lives in
// internal/cli so it can be exercised by unit tests without spawning a process.
package main

import (
	"os"

	"fim/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
