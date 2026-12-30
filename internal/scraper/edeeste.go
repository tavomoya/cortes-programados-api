package scraper

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

const edeesteURL = "https://edeeste.com.do/programa-de-mantenimiento/"

// Edeeste publishes a list of weekly PDFs, newest first.
type Edeeste struct{}

func (Edeeste) Company() string { return outage.EDEEste }

func (Edeeste) Fetch(ctx context.Context) ([]Announcement, error) {
	doc, err := getPage(ctx, edeesteURL)
	if err != nil {
		return nil, err
	}
	files := edeesteFiles(doc)
	if len(files) == 0 {
		return nil, errors.New("no announcements in the list; the page may have changed")
	}
	return fetchEach(files, func(url string) ([]outage.Outage, error) { return fetchDocument(ctx, url) })
}

func edeesteFiles(doc *goquery.Document) []string {
	var files []string
	doc.Find("[data-downloadurl]").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		raw, _ := s.Attr("data-downloadurl")
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Query().Get("wpdmdl") == "" {
			return true
		}
		// "refresh" changes on every visit; without it the URL is a stable key.
		u.RawQuery = url.Values{"wpdmdl": {u.Query().Get("wpdmdl")}}.Encode()
		if f := u.String(); len(files) == 0 || files[len(files)-1] != f {
			files = append(files, f)
		}
		return len(files) < latest
	})
	return files
}
