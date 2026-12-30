// Command cortes-programados-api collects the scheduled power outages that the
// Dominican electricity distributors publish and serves them as JSON.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tavomoya/cortes-programados-api/internal/scraper"
	"github.com/tavomoya/cortes-programados-api/internal/server"
	"github.com/tavomoya/cortes-programados-api/internal/store"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	if err := run(); err != nil {
		slog.Error("exiting", "error", err)
		os.Exit(1)
	}
}

func run() error {
	port := flag.String("port", env("PORT", "9000"), "port to listen on (PORT)")
	dbPath := flag.String("db", env("DB_PATH", "cortes.db"), "SQLite file (DB_PATH)")
	every := flag.String("every", env("SCRAPE_EVERY", "3h"), "time between scrapes (SCRAPE_EVERY)")
	once := flag.Bool("once", false, "scrape once and exit, without serving")
	flag.Parse()

	interval, err := time.ParseDuration(*every)
	if err != nil || interval < time.Minute {
		return fmt.Errorf("invalid scrape interval %q: use at least 1m", *every)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	if *once {
		return scraper.Run(ctx, st, sources())
	}

	srv := &http.Server{
		Addr:              ":" + *port,
		Handler:           server.New(st, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
	}
	scraped := make(chan struct{})
	go func() {
		defer close(scraped)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			// Run logs each failure and records it for /v1/sources.
			_ = scraper.Run(ctx, st, sources())
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	slog.Info("listening", "port", *port, "every", interval)
	err = srv.ListenAndServe()
	stop()
	<-scraped
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func sources() []scraper.Source {
	return []scraper.Source{scraper.Edenorte{}, scraper.Edesur{}, scraper.Edeeste{}}
}
