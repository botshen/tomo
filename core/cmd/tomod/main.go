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

	"tomo.dev/core/internal/config"
	"tomo.dev/core/internal/discover"
	"tomo.dev/core/internal/model"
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
	runner := runtime.NewMultiRunner(cfgStore)
	svc := room.NewService(dataDir, runner)

	// Warm catalog discovery and seed an initial real-model chat if workspace is empty.
	go func() {
		cat := discover.Catalog(cfgStore.Get())
		if len(svc.ListRooms("")) == 0 && len(cat) > 0 {
			first := cat[0]
			svc.CreateRoom("新对话", []model.Member{
				{
					Alias:       first.Alias,
					Engine:      first.Engine,
					EndpointID:  first.EndpointID,
					Model:       first.Model,
					Effort:      first.DefaultEffort,
					AvatarColor: first.AvatarColor,
					AvatarGlyph: first.AvatarGlyph,
					IsSteward:   true,
				},
			}, "")
		}
	}()

	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(svc, cfgStore),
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
