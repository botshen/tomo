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
	"tomo.dev/core/internal/instance"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
	"tomo.dev/core/internal/server"
)

func main() {
	managed := os.Getenv("TOMO_MANAGED")
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal("cannot determine Tomo home")
	}
	var profile instance.Profile
	if managed != "" {
		profile, err = instance.New(home, managed)
		if err != nil || profile.Prepare() != nil || os.Getenv("TOMO_ADDR") != profile.Addr ||
			os.Getenv("TOMO_DATA_DIR") != profile.Data || os.Getenv("TOMO_API_URL") != profile.URL() {
			log.Fatal("invalid managed Tomo environment")
		}
	}
	addr := os.Getenv("TOMO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:4789"
	}
	dataDir := os.Getenv("TOMO_DATA_DIR")
	if dataDir == "" {
		dataDir = filepath.Join(home, ".tomo")
	}

	// Reserve the port before opening the chat database. A second launch must
	// never "recover" and overwrite another running daemon's tasks.
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("tomod cannot open the configured port. Check for another running instance.")
	}
	defer listener.Close()
	lock, err := instance.Lock(dataDir, "service.lock")
	if err != nil {
		log.Fatal("cannot lock Tomo data directory")
	}
	defer lock.Close()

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
	gate := instance.NewGate(profile, os.Getenv("TOMO_RELEASE"), func() instance.Status {
		var s instance.Status
		s.Tasks, s.Checks, s.Terminals, s.Storage = svc.Workload()
		return s
	})
	var api http.Handler = server.NewWithProfile(svc, agentStore, cfgStore, managed)
	if managed != "" {
		if svc.StorageIssue() != "" {
			log.Fatal("managed Tomo storage unavailable")
		}
		control, err := gate.Listen()
		if err != nil {
			log.Fatal("cannot open Tomo control socket")
		}
		defer control.Close()
		api = gate.Wrap(api)
	}
	srv := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return connections },
		Addr:              addr,
		Handler:           api,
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
	select {
	case <-stop:
	case <-gate.Stop():
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownConnections()
	_ = srv.Shutdown(ctx)
	svc.Shutdown(ctx)
}
