package main

import (
	"os"

	"nn/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
