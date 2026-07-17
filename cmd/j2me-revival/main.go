// Command j2me-revival is the future desktop engine host.
package main

import (
	"fmt"
	"os"

	"github.com/j2me-revival/j2me-revival/internal/config"
	"github.com/j2me-revival/j2me-revival/internal/logger"
)

func main() {
	cfg, err := config.FromEnvironment()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	log := logger.New(os.Stderr, cfg.LogLevel)
	log.Info("j2me-revival engine scaffold", "status", "not implemented")
}
