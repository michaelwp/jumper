// Command jumper is a small coding agent for the terminal.
package main

import (
	"fmt"
	"os"

	"jumper/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "jumper:", err)
		os.Exit(1)
	}
}
