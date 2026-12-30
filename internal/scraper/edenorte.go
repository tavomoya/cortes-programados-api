package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

const edenorteURL = "https://edenorte.com.do/category/programa-de-mantenimiento-de-redes/"

// latest is how many weekly announcements to read: this week and next.
const latest = 2

// Edenorte publishes a weekly post that links one PDF per zone and, most weeks,
// a PDF with all of them. Older posts link a spreadsheet.
type Edenorte struct{}

func (Edenorte) Company() string { return outage.EDENorte }

func (Edenorte) Fetch(ctx context.Context) ([]Announcement, error) {
	doc, err := getPage(ctx, edenorteURL)
	if err != nil {
		return nil, err
	}
	posts := edenortePosts(doc)
	if len(posts) == 0 {
		return nil, errors.New("no announcements in the list; the page may have changed")
	}
	return fetchEach(posts, func(url string) ([]outage.Outage, error) {
		post, err := getPage(ctx, url)
		if err != nil {
			return nil, err
		}
		files := edenorteFiles(post)
		if len(files) == 0 {
			return nil, errors.New("the post links no schedule file")
		}
		var all []outage.Outage
		for _, file := range files {
			list, err := fetchDocument(ctx, file)
			if err != nil {
				return nil, err
			}
			all = append(all, list...)
		}
		return all, nil
	})
}

func edenortePosts(doc *goquery.Document) []string {
	var posts []string
	doc.Find("article.programa-de-mantenimiento-de-redes").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if url, ok := s.Find("a[href]").First().Attr("href"); ok {
			posts = append(posts, url)
		}
		return len(posts) < latest
	})
	return posts
}

// edenorteFiles returns the file that covers every zone when there is one, and
// all the linked files otherwise.
func edenorteFiles(post *goquery.Document) []string {
	var files []string
	whole := ""
	seen := map[string]bool{}
	post.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		url, _ := s.Attr("href")
		name := strings.ToLower(url[strings.LastIndex(url, "/")+1:])
		if !strings.Contains(url, "/transparencia/") || seen[url] ||
			!(strings.HasSuffix(name, ".pdf") || strings.HasSuffix(name, ".xlsx")) {
			return
		}
		seen[url] = true
		files = append(files, url)
		if n := strings.NewReplacer("-", "", "_", "").Replace(name); strings.Contains(n, "zonanorte") || strings.HasSuffix(n, ".xlsx") {
			whole = url
		}
	})
	if whole != "" {
		return []string{whole}
	}
	return files
}

func getPage(ctx context.Context, url string) (*goquery.Document, error) {
	body, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	return goquery.NewDocumentFromReader(bytes.NewReader(body))
}

func fetchDocument(ctx context.Context, url string) ([]outage.Outage, error) {
	data, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	pages, err := readDocument(ctx, data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	list, problems, err := parseDocument(pages, time.Now())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	for _, p := range problems {
		slog.Warn("row skipped", "file", url, "problem", p)
	}
	return list, nil
}

// fetchEach reads announcements one by one and keeps the readable ones.
func fetchEach(urls []string, fetch func(url string) ([]outage.Outage, error)) ([]Announcement, error) {
	var anns []Announcement
	var errs []error
	for _, url := range urls {
		list, err := fetch(url)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", url, err))
			continue
		}
		anns = append(anns, Announcement{URL: url, Outages: list})
	}
	return anns, errors.Join(errs...)
}
