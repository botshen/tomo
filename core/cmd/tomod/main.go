package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tomo.dev/core/internal/agents"
	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/server"
)

func main() {
	addr := os.Getenv("TOMO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:4789"
	}
	dataDir := os.Getenv("TOMO_DATA_DIR")
	if dataDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			dataDir = filepath.Join(home, ".tomo")
		}
	}

	cfgStore := config.NewStore(dataDir)
	agentStore := agents.NewStore(dataDir)
	runner := runtime.NewMultiRunner(cfgStore)
	svc := room.NewService(dataDir, runner)

	// Warm local CLI discovery in the background without pre-creating any agents or rooms.
	go func() {
		_ = discover.Catalog(cfgStore.Get())
	}()

	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(svc, agentStore, cfgStore),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("tomod listening on http://%s (data=%s)", addr, dataDir)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("tomod failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
