// Command minio-manager serves a web UI for managing MinIO users, groups,
// policies, access keys and buckets through the MinIO Admin API.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	minimanager "github.com/burnacid/minio-manager"
	"github.com/burnacid/minio-manager/internal/api"
	"github.com/burnacid/minio-manager/internal/changelog"
	"github.com/burnacid/minio-manager/internal/session"
	"github.com/burnacid/minio-manager/internal/store"
	"github.com/burnacid/minio-manager/internal/vault"
	"github.com/burnacid/minio-manager/web"
)

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		log.Fatalf("%s: invalid boolean %q", key, v)
	}
	return b
}

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ttl, err := time.ParseDuration(env("SESSION_TTL", "8h"))
	if err != nil || ttl <= 0 {
		log.Fatalf("SESSION_TTL: invalid duration")
	}
	dataDir := env("DATA_DIR", "/data")
	db, err := store.Open(dataDir)
	if err != nil {
		log.Fatalf("cannot open data store in %s: %v", dataDir, err)
	}

	cfg := api.Config{
		CookieSecure: envBool("COOKIE_SECURE", false),
		SessionTTL:   ttl,
		Version:      version,
		PublicURL:    strings.TrimRight(env("PUBLIC_URL", ""), "/"),
		Repository:   minimanager.Repository,
		Changelog:    changelog.Parse(minimanager.Changelog),
	}
	if db.UserCount() == 0 {
		cfg.SetupToken = env("SETUP_TOKEN", "")
		if cfg.SetupToken == "" {
			cfg.SetupToken = hex.EncodeToString(vault.Random(16))
		}
		log.Printf("No accounts yet. Open the web UI and create the first account with setup token: %s", cfg.SetupToken)
	}

	static, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		log.Fatal(err)
	}

	sessions := session.NewStore(ttl)
	defer sessions.Close()

	addr := env("LISTEN_ADDR", ":8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.New(cfg, sessions, db, static),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("minio-manager %s listening on %s (data: %s)", version, addr, dataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
