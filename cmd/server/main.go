package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"ptzdecklite/internal/services"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := services.RunServer(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
