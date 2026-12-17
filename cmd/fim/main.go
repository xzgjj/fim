// Command fim is the FIM command-line entrypoint. Business logic lives in
// pkg/cli so it can be exercised by unit tests without spawning a process.
package main

import (
	"os"

	"fim/pkg/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
