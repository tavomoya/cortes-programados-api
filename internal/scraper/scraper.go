// Package scraper runs the per-distributor scrapers and stores their results.
package scraper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
	"github.com/tavomoya/cortes-programados-api/internal/store"
)

// Announcement is one published schedule and the outages in it.
type Announcement struct {
	URL     string
	Outages []outage.Outage
}

// Source reads the current announcements of one distributor. It may return
// announcements together with an error when only some could be read.
type Source interface {
	Company() string
	Fetch(ctx context.Context) ([]Announcement, error)
}

// Run scrapes every source. One failing source never blocks the others, and a
// failure keeps the data stored earlier.
func Run(ctx context.Context, st *store.Store, sources []Source) error {
	var errs []error
	for _, src := range sources {
		n, err := runOne(ctx, st, src)
		if err != nil {
			err = fmt.Errorf("%s: %w", src.Company(), err)
			errs = append(errs, err)
			slog.Error("scrape failed", "company", src.Company(), "saved", n, "error", err)
		} else {
			slog.Info("scrape finished", "company", src.Company(), "saved", n)
		}
		if err := st.RecordRun(ctx, src.Company(), time.Now(), err); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func runOne(ctx context.Context, st *store.Store, src Source) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	anns, fetchErr := src.Fetch(ctx)
	saved := 0
	for _, a := range anns {
		for i := range a.Outages {
			a.Outages[i].Company = src.Company()
			a.Outages[i].SourceURL = a.URL
		}
		if err := st.ReplaceSource(ctx, a.URL, a.Outages); err != nil {
			return saved, errors.Join(fetchErr, err)
		}
		saved += len(a.Outages)
	}
	return saved, fetchErr
}

const maxBody = 20 << 20

var client = &http.Client{Timeout: 45 * time.Second}

// Get downloads a page or file.
func Get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cortes-programados/1.0")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("GET %s: body over %d bytes", url, maxBody)
	}
	return body, nil
}
