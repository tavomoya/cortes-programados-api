package scraper

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

// The files in testdata are schedules as the distributors published them.
func parseFile(t *testing.T, name string, now time.Time) []outage.Outage {
	t.Helper()
	python := os.Getenv("PYTHON")
	if python == "" {
		python = "python3"
	}
	if os.Getenv("CI") == "" && exec.Command(python, "-I", "-c", "import pdfplumber, openpyxl").Run() != nil {
		t.Skip("needs the packages in requirements.txt")
	}
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readDocument(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	list, problems, err := parseDocument(pages, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf("skipped row: %v", p)
	}
	return list
}

func find(t *testing.T, list []outage.Outage, circuit, start string) outage.Outage {
	t.Helper()
	for _, o := range list {
		if o.Circuit == circuit && o.Start.Format("2006-01-02 15:04") == start {
			return o
		}
	}
	t.Fatalf("no outage for %s at %s among %d", circuit, start, len(list))
	return outage.Outage{}
}

func check(t *testing.T, o outage.Outage, province, municipality, end, firstSector string) {
	t.Helper()
	if o.Province != province || o.Municipality != municipality || o.End.Format("2006-01-02 15:04") != end || o.Sectors[0] != firstSector {
		t.Errorf("got %+v", o)
	}
}

func TestDocuments(t *testing.T) {
	december := time.Date(2026, 12, 14, 12, 0, 0, 0, outage.Location)
	for _, tc := range []struct {
		file  string
		count int
		check func(t *testing.T, list []outage.Outage)
	}{
		{"edenorte-2026-12-14.pdf", 129, func(t *testing.T, list []outage.Outage) {
			check(t, find(t, list, "PBAJ701", "2026-12-14 12:00"), "La Vega", "Concepción de La Vega", "2026-12-14 18:00", "La Jagua")
			// This list continues in a second row.
			nagua := find(t, list, "NAGU101", "2026-12-14 10:30")
			if last := nagua.Sectors[len(nagua.Sectors)-1]; last != "URBANIZACION CARIDAD CAMPOS NIETO" {
				t.Errorf("last sector %q", last)
			}
		}},
		{"edenorte-2026-10-19.xlsx", 242, func(t *testing.T, list []outage.Outage) {
			check(t, find(t, list, "SALC104", "2026-10-19 10:00"), "Hermanas Mirabal", "Salcedo", "2026-10-19 15:00", "Clavijo")
		}},
		{"edeeste-2026-12-14.pdf", 85, func(t *testing.T, list []outage.Outage) {
			check(t, find(t, list, "CONS02", "2026-12-14 08:20"), "San Pedro de Macorís", "San Pedro de Macoris", "2026-12-14 14:20", "Barrio Inmaculada Concepcion")
			check(t, find(t, list, "BRUJ01", "2026-12-15 09:20"), "Santo Domingo", "Santo Domingo Este", "2026-12-15 15:20", "Bella Vista")
		}},
		{"edeeste-2026-12-07-two-days.pdf", 94, func(t *testing.T, list []outage.Outage) {
			check(t, find(t, list, "BOCA02", "2026-12-07 09:20"), "Santo Domingo", "Boca Chica", "2026-12-07 15:20", "Andres")
			check(t, find(t, list, "BAYA01", "2026-12-08 09:20"), "Monte Plata", "Bayaguana", "2026-12-08 15:20", "Batey Monolo")
			check(t, find(t, list, "ROPU01", "2026-12-08 09:20"), "La Romana", "La Romana", "2026-12-08 15:20", "Barrio Blanco")
		}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			list := parseFile(t, tc.file, december)
			if len(list) != tc.count {
				t.Errorf("%d outages, want %d", len(list), tc.count)
			}
			tc.check(t, list)
		})
	}
}

func TestUnreadableDocumentIsRefused(t *testing.T) {
	cell := func(s string) *string { return &s }
	doc := make([]page, 1)
	doc[0].Tables = make([]table, 1)
	rows := &doc[0].Tables[0]
	for _, r := range [][]*string{
		{cell("Provincia"), cell("Municipio"), cell("Circuito"), cell("Fecha"), cell("Periodo"), cell("Zonas Afectadas")},
		{cell("Santiago"), cell("Tamboril"), cell("A1"), cell("14-12-2026"), cell("9:00 A.M. a 1:00 P.M."), cell("Centro")},
		{cell("DoSmanitnog"), cell("x"), cell("A2"), cell("14-12-2026"), cell("9:00 A.M. a 1:00 P.M."), cell("Centro")},
	} {
		rows.Rows = append(rows.Rows, struct {
			Top   float64   `json:"top"`
			Cells []*string `json:"cells"`
		}{Cells: r})
	}
	if list, _, err := parseDocument(doc, time.Now()); err == nil || list != nil {
		t.Errorf("got %v, %v; want an error", list, err)
	}
}

func TestDayTitle(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, outage.Location)
	for title, want := range map[string]string{
		"LUNES 28 DE DICIEMBRE": "2026-12-28",
		"VIERNES 01 DE ENERO":   "2027-01-01",
		"LUNES 01 DE ENERO":     "", // a Friday
		"":                      "",
	} {
		got, err := parseDayTitle(title, now)
		if (err != nil) != (want == "") || (err == nil && got.Format("2006-01-02") != want) {
			t.Errorf("%q: got %v, %v", title, got, err)
		}
	}
}

func TestPeriod(t *testing.T) {
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, outage.Location)
	for in, want := range map[string]string{
		"10:00 a 16:00":           "10 10:00 - 10 16:00",
		"9:00 A.M. a 12:00 P.M.":  "10 09:00 - 10 12:00",
		"12:20 am – 6:20 am":      "10 00:20 - 10 06:20",
		"8:20 a. m. – 4:20 p. m.": "10 08:20 - 10 16:20",
		"10:00 pm – 4:00 am":      "10 22:00 - 11 04:00",
		"9:00 am":                 "",
		"9:00 am – 8:00 am":       "", // 23 hours
		"13:00 pm – 4:00 pm":      "",
	} {
		start, end, err := parsePeriod(in, day)
		got := ""
		if err == nil {
			got = start.Format("02 15:04") + " - " + end.Format("02 15:04")
		}
		if got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
}

func parseHTML(t *testing.T, html string) *goquery.Document {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestEdenorteFiles(t *testing.T) {
	const base = "https://edenorte.com.do/transparencia//2026/12/"
	mao, zone := `<a href="`+base+`Mao.pdf">PDF</a>`, `<a href="`+base+`EDENORTE_Zona_Norte.pdf">PDF</a>`
	if got := edenorteFiles(parseHTML(t, mao+zone+mao)); len(got) != 1 || got[0] != base+"EDENORTE_Zona_Norte.pdf" {
		t.Errorf("with a full file: %v", got)
	}
	if got := edenorteFiles(parseHTML(t, mao+mao+`<a href="/contacto">x</a>`)); len(got) != 1 || got[0] != base+"Mao.pdf" {
		t.Errorf("without a full file: %v", got)
	}
}

func TestEdesurRefusesUnknownMarkup(t *testing.T) {
	week := func(day string) *goquery.Document {
		return parseHTML(t, `<div id="pills-tabContent"><div class="tab-pane"> No hay trabajos de mantenimiento programados para el lunes.</div>`+day+`</div>`)
	}
	if err := edesurEmptyWeek(week("")); err != nil {
		t.Error(err)
	}
	for _, doc := range []*goquery.Document{week(`<div class="tab-pane">Azua 9:00 a 12:00</div>`), parseHTML(t, "<p>Mantenimiento</p>")} {
		if edesurEmptyWeek(doc) == nil {
			t.Error("want an error")
		}
	}
}
