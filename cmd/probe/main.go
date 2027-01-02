package main

import (
	"os"

	"github.com/alphawavesystems/flutter-probe/internal/buildversion"
	"github.com/alphawavesystems/flutter-probe/internal/cli"
)

func main() {
	cli.Version = buildversion.Current(cli.Version)
	if err := cli.Execute(); err != nil {
		os.Exit(cli.ExitCode(err))
	}
}
