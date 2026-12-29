package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/codename-dev/codename/internal/agent/bootstrap"
)

var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("codename-agent", version)
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		return bootstrap.Run(ctx, os.Args[1:], os.Stdout)
	}
	return bootstrap.Run(ctx, os.Args[1:], os.Stderr)
}
