package main

import (
	"context"
	"log"
	"net"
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

	// Reserve the port before opening the chat database. A second launch must
	// never "recover" and overwrite another running daemon's tasks.
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("tomod cannot open the configured port. Check for another running instance.")
	}
	defer listener.Close()

	cfgStore := config.NewStore(dataDir)
	agentStore := agents.NewStore(dataDir)
	runner := runtime.NewMultiRunner(cfgStore)
	svc := room.NewService(dataDir, runner)

	// Warm local CLI discovery in the background without pre-creating any agents or rooms.
	go func() {
		_ = discover.Catalog(cfgStore.Get())
	}()

	// Cancel SSE and long-poll requests before draining HTTP. Waiting model
	// tasks are checkpointed separately from client connections.
	connections, shutdownConnections := context.WithCancel(context.Background())
	defer shutdownConnections()
	srv := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return connections },
		Addr:              addr,
		Handler:           server.New(svc, agentStore, cfgStore),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Print("tomod starting")
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Fatal("tomod failed to serve requests")
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownConnections()
	_ = srv.Shutdown(ctx)
	svc.Shutdown(ctx)
}
