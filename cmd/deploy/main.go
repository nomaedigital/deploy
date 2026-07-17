package main

import (
	"fmt"
	"os"

	"github.com/nomaedigital/deploy/internal/app"
)

func main() {
	if err := app.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(app.ExitCode(err))
	}
}
