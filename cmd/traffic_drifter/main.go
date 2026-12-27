package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/sedyh/remna-traffic-drifter-bot/internal/config"
	"github.com/sedyh/remna-traffic-drifter-bot/internal/runner"
)

func main() {
	checkOnly := flag.Bool("check", false, "report coverage without sending Telegram messages or writing state")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	r, err := runner.New(cfg, log)
	if err != nil {
		log.Error("init", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *checkOnly {
		if err := r.CheckOnly(ctx); err != nil {
			log.Error("check", "err", err)
			os.Exit(1)
		}
		return
	}
	r.Loop(ctx)
}
