package main

import (
	"os"

	"github.com/cwink/skillcheck/internal/cli"
)

func main() {
	isTTY := false
	if info, err := os.Stdout.Stat(); err == nil {
		isTTY = info.Mode()&os.ModeCharDevice != 0
	}

	code := cli.Run(os.Args[1:], cli.Options{
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Getenv:      os.Getenv,
		StdoutIsTTY: isTTY,
	})
	os.Exit(code)
}
