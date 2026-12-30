package scraper

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

const edesurURL = "https://www.edesur.com.do/enlaces-empresa/mantenimientos-programados/"

// Edesur publishes one page with a tab per day of the current week.
//
// Only weeks without work had been published when this was written, so the
// markup of a day with outages is not known yet. Such a day is reported as an
// error that quotes the page, instead of guessing at its meaning.
type Edesur struct{}

func (Edesur) Company() string { return outage.EDESur }

func (Edesur) Fetch(ctx context.Context) ([]Announcement, error) {
	doc, err := getPage(ctx, edesurURL)
	if err != nil {
		return nil, err
	}
	if err := edesurEmptyWeek(doc); err != nil {
		return nil, err
	}
	return []Announcement{{URL: edesurURL}}, nil
}

func edesurEmptyWeek(doc *goquery.Document) error {
	days := doc.Find("#pills-tabContent > .tab-pane")
	if days.Length() == 0 {
		return errors.New("no days on the page; it may have changed")
	}
	var errs []error
	days.Each(func(_ int, day *goquery.Selection) {
		text := strings.Join(strings.Fields(day.Text()), " ")
		if !strings.HasPrefix(text, "No hay trabajos de mantenimiento programados") {
			if r := []rune(text); len(r) > 300 {
				text = string(r[:300]) + "…"
			}
			errs = append(errs, fmt.Errorf("unsupported day format: %q", text))
		}
	})
	return errors.Join(errs...)
}
