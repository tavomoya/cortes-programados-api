package scraper

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

//go:embed tables.py
var tablesScript string

type page struct {
	Headings []heading `json:"headings"`
	Tables   []table   `json:"tables"`
}

type heading struct {
	Text string  `json:"text"`
	X    float64 `json:"x"`
	Top  float64 `json:"top"`
}

type table struct {
	Columns []*[2]float64 `json:"columns"` // left and right edges; empty for XLSX
	Rows    []struct {
		Top   float64   `json:"top"`
		Cells []*string `json:"cells"`
	} `json:"rows"`
}

// readDocument extracts the tables of a PDF or XLSX file. It needs Python with
// pdfplumber and openpyxl; PYTHON names the interpreter to use.
func readDocument(ctx context.Context, data []byte) ([]page, error) {
	f, err := os.CreateTemp("", "cortes-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	python := os.Getenv("PYTHON")
	if python == "" {
		python = "python3"
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, python, "-I", "-c", tablesScript, f.Name())
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		return nil, fmt.Errorf("read tables: %w: %s", err, msg[strings.LastIndex(msg, "\n")+1:])
	}
	var pages []page
	if err := json.Unmarshal(stdout.Bytes(), &pages); err != nil {
		return nil, fmt.Errorf("read tables: %w", err)
	}
	return pages, nil
}

// group maps the fields of one schedule to columns. Edeeste prints two days
// side by side, so one table can hold several groups.
type group struct {
	province, municipality, circuit, code, date, sectors, reason int
	left, right                                                  float64
	// clipped marks a group after an unnamed column. On two-day pages that
	// column swallows the first letters of the province.
	clipped bool
}

func findGroups(t table, cells []*string) []group {
	var groups []group
	for i := range cells {
		name := outage.Fold(cellText(cells, i))
		if name == "provincia" {
			g := group{province: i, municipality: -1, circuit: -1, code: -1, date: -1, sectors: -1, reason: -1}
			g.clipped = len(groups) > 0 && cellText(cells, i-1) == ""
			groups = append(groups, g)
		}
		if len(groups) == 0 {
			continue
		}
		g := &groups[len(groups)-1]
		switch {
		case name == "municipio":
			g.municipality = i
		case name == "circuito":
			g.circuit = i
		case name == "codigo":
			g.code = i
		case name == "fecha":
			g.date = i
		case strings.HasPrefix(name, "zonas") || strings.HasPrefix(name, "sectores"):
			g.sectors = i
		case name == "causa":
			g.reason = i
		}
	}
	out := groups[:0]
	for i, g := range groups {
		if g.sectors < 0 || g.circuit < 0 {
			continue
		}
		last := len(cells) - 1
		if i+1 < len(groups) {
			last = groups[i+1].province - 1
		}
		for c := g.province; c <= last && c < len(t.Columns); c++ {
			if edges := t.Columns[c]; edges != nil {
				if g.right == 0 {
					g.left = edges[0]
				}
				g.right = edges[1]
			}
		}
		out = append(out, g)
	}
	return out
}

func cellText(cells []*string, i int) string {
	if i < 0 || i >= len(cells) || cells[i] == nil {
		return ""
	}
	return strings.Join(strings.Fields(*cells[i]), " ")
}

// parseDocument turns the tables of a published schedule into outages. Rows it
// cannot read are returned as problems. When more than one row in five is
// unreadable the layout is not the expected one, and the whole file is refused
// rather than publishing a misleading part of it.
func parseDocument(pages []page, now time.Time) (list []outage.Outage, problems []error, err error) {
	var day heading // last day title seen, for tables that continue on a new page
	for n, p := range pages {
		for _, t := range p.Tables {
			var groups []group
			previous := []int{len(list) - 1} // index in list of each group's last outage
			for _, row := range t.Rows {
				if g := findGroups(t, row.Cells); len(g) > 0 {
					groups = g
					for len(previous) < len(groups) {
						previous = append(previous, -1)
					}
					continue
				}
				for i, g := range groups {
					if more := overflow(row.Cells, g); len(more) > 0 && previous[i] >= 0 {
						o := &list[previous[i]]
						o.Sectors = append(o.Sectors, more...)
						continue
					}
					title, found := dayAbove(p.Headings, g, row.Top)
					if found {
						day = title
					} else if len(groups) == 1 {
						title = day
					}
					o, ok, err := parseRow(row.Cells, g, title.Text, now)
					if err != nil {
						problems = append(problems, fmt.Errorf("page %d: %w", n+1, err))
					} else if ok {
						list = append(list, o)
						previous[i] = len(list) - 1
					}
				}
			}
		}
	}
	if len(list) == 0 {
		return nil, problems, errors.New("no outages found in the document")
	}
	if total := len(list) + len(problems); len(problems)*5 > total {
		return nil, problems, fmt.Errorf("%d of %d rows are unreadable, first: %w", len(problems), total, problems[0])
	}
	return list, problems, nil
}

// overflow returns the sectors of a row that holds nothing else: a long list
// that did not fit in the cell above, or on the previous page.
func overflow(cells []*string, g group) []string {
	for i := g.province; i < g.sectors; i++ {
		if cellText(cells, i) != "" {
			return nil
		}
	}
	return outage.SplitSectors(cellText(cells, g.sectors))
}

func dayAbove(titles []heading, g group, top float64) (best heading, found bool) {
	for _, h := range titles {
		if h.Top <= top && h.X >= g.left && h.X <= g.right && (!found || h.Top > best.Top) {
			best, found = h, true
		}
	}
	return best, found
}

// clippedProvince recovers a province whose text is split over the unnamed
// column and its own. When it is lost, some municipalities still name it.
func clippedProvince(cells []*string, g group) (string, bool) {
	municipality := cellText(cells, g.municipality)
	if strings.HasPrefix(outage.Fold(municipality), "santo domingo ") {
		municipality = "Santo Domingo"
	}
	if name, ok := outage.ProvinceEnding(cellText(cells, g.province)); ok {
		return name, true
	}
	if name, ok := outage.Province(cellText(cells, g.province-1)); ok {
		return name, true
	}
	return outage.Province(municipality)
}

func parseRow(cells []*string, g group, title string, now time.Time) (o outage.Outage, ok bool, err error) {
	circuit := cellText(cells, g.circuit)
	timesFrom := max(g.circuit, g.date, g.code) + 1
	if g.code >= 0 {
		circuit = cellText(cells, g.code)
	}
	var period []string
	for i := timesFrom; i < g.sectors; i++ {
		period = append(period, cellText(cells, i))
	}
	hours := strings.TrimSpace(strings.Join(period, " "))
	rawProvince := cellText(cells, g.province)
	sectors := outage.SplitSectors(cellText(cells, g.sectors))
	if circuit == "" && hours == "" && rawProvince == "" && len(sectors) == 0 {
		return o, false, nil
	}
	fail := func(err error) (outage.Outage, bool, error) {
		return outage.Outage{}, false, fmt.Errorf("circuit %q: %w", circuit, err)
	}

	province, known := outage.Province(rawProvince)
	if !known && g.clipped {
		province, known = clippedProvince(cells, g)
	}
	if !known {
		return fail(fmt.Errorf("unknown province %q", rawProvince))
	}
	if len(sectors) == 0 {
		return fail(errors.New("no sectors"))
	}
	var day time.Time
	if g.date >= 0 {
		day, err = time.ParseInLocation("02-01-2006", strings.ReplaceAll(cellText(cells, g.date), "/", "-"), outage.Location)
	} else {
		day, err = parseDayTitle(title, now)
	}
	if err != nil {
		return fail(err)
	}
	start, end, err := parsePeriod(hours, day)
	if err != nil {
		return fail(err)
	}
	return outage.Outage{
		Province: province, Municipality: cellText(cells, g.municipality), Circuit: circuit,
		Sectors: sectors, Reason: cellText(cells, g.reason), Start: start, End: end,
	}, true, nil
}

var months = map[string]time.Month{
	"enero": 1, "febrero": 2, "marzo": 3, "abril": 4, "mayo": 5, "junio": 6, "julio": 7, "agosto": 8,
	"septiembre": 9, "setiembre": 9, "octubre": 10, "noviembre": 11, "diciembre": 12,
}

var weekdays = map[string]time.Weekday{
	"domingo": 0, "lunes": 1, "martes": 2, "miercoles": 3, "jueves": 4, "viernes": 5, "sabado": 6,
}

// parseDayTitle reads "LUNES 14 DE DICIEMBRE". The title has no year, so it
// takes the one that puts the day closest to now, and uses the weekday to
// catch typos in the announcement.
func parseDayTitle(title string, now time.Time) (time.Time, error) {
	words := strings.Fields(outage.Fold(title))
	if len(words) != 4 {
		return time.Time{}, fmt.Errorf("no day title above the row (%q)", title)
	}
	weekday, okDay := weekdays[words[0]]
	month, okMonth := months[words[3]]
	number, err := strconv.Atoi(words[1])
	if !okDay || !okMonth || err != nil {
		return time.Time{}, fmt.Errorf("bad day title %q", title)
	}
	var best time.Time
	for year := now.Year() - 1; year <= now.Year()+1; year++ {
		d := time.Date(year, month, number, 0, 0, 0, 0, outage.Location)
		if best.IsZero() || d.Sub(now).Abs() < best.Sub(now).Abs() {
			best = d
		}
	}
	if best.Weekday() != weekday || best.Day() != number {
		return time.Time{}, fmt.Errorf("day title %q does not match the calendar", title)
	}
	return best, nil
}

var clock = regexp.MustCompile(`(\d{1,2}):(\d{2})(?:\s*([ap])\.?\s*m\b)?`)

// parsePeriod reads "8:20 am – 2:20 pm", "9:00 A.M. a 6:00 P.M." or
// "10:00 a 16:00".
func parsePeriod(s string, day time.Time) (start, end time.Time, err error) {
	bad := fmt.Errorf("unreadable hours %q", s)
	found := clock.FindAllStringSubmatch(strings.ToLower(s), -1)
	if len(found) != 2 {
		return start, end, bad
	}
	var at [2]time.Time
	for i, m := range found {
		hour, _ := strconv.Atoi(m[1])
		minute, _ := strconv.Atoi(m[2])
		if m[3] != "" {
			if hour < 1 || hour > 12 {
				return start, end, bad
			}
			hour %= 12
			if m[3] == "p" {
				hour += 12
			}
		}
		if hour > 24 || minute > 59 {
			return start, end, bad
		}
		at[i] = time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, outage.Location)
	}
	if !at[1].After(at[0]) {
		at[1] = at[1].AddDate(0, 0, 1) // the work runs past midnight
	}
	if at[1].Sub(at[0]) > 16*time.Hour {
		return start, end, fmt.Errorf("implausible hours %q", s)
	}
	return at[0], at[1], nil
}
