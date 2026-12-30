package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
	"github.com/tavomoya/cortes-programados-api/internal/store"
)

func at(day, hour int) time.Time {
	return time.Date(2026, 3, day, hour, 0, 0, 0, outage.Location)
}

func setup(t *testing.T) (*store.Store, func(path string) (int, []outage.Outage)) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h := New(st, func() time.Time { return at(10, 22) })
	return st, func(path string) (int, []outage.Outage) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		var body struct{ Outages []outage.Outage }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return rec.Code, body.Outages
	}
}

func TestOutageFilters(t *testing.T) {
	st, get := setup(t)
	list := []outage.Outage{
		{Company: outage.EDENorte, Province: "Santiago", Circuit: "CANA105", Sectors: []string{"Los Jardines"}, Start: at(10, 9), End: at(10, 14)},
		{Company: outage.EDENorte, Province: "Santiago Rodríguez", Sectors: []string{"Sabaneta"}, Start: at(11, 9), End: at(11, 14)},
		{Company: outage.EDENorte, Province: "La Vega", Sectors: []string{"Jarabacoa"}, Start: at(17, 9), End: at(17, 14)},
	}
	if err := st.ReplaceSource(context.Background(), "u", list); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		"/v1/outages": 2, // today at 22:00 DR time, plus 6 days
		"/v1/outages?from=2026-03-10&to=2026-03-10": 1,
		"/v1/outages?from=2026-03-01&to=2026-03-31": 3,
		"/v1/outages?province=santiago":             1, // not Santiago Rodríguez
		"/v1/outages?province=Santiago+Rodriguez":   1,
		"/v1/outages?q=jardínes":                    1,
		"/v1/outages?q=cana105":                     1,
		"/v1/outages?q=nada":                        0,
		"/v1/outages?company=edesur":                0,
	} {
		if code, got := get(path); code != 200 || len(got) != want {
			t.Errorf("%s: code %d, %d outages, want %d", path, code, len(got), want)
		}
	}
	for _, path := range []string{
		"/v1/outages?from=ayer", "/v1/outages?from=2026-03-10&to=2026-03-09", "/v1/outages?from=2026-01-01&to=2026-12-31",
	} {
		if code, _ := get(path); code != 400 {
			t.Errorf("%s: code %d, want 400", path, code)
		}
	}
}

func TestReplaceSourceDropsWithdrawnOutages(t *testing.T) {
	st, get := setup(t)
	a := outage.Outage{Province: "A", Sectors: []string{"x"}, Start: at(10, 9), End: at(10, 10)}
	b := outage.Outage{Province: "B", Sectors: []string{"y"}, Start: at(10, 9), End: at(10, 10)}
	for _, list := range [][]outage.Outage{{a, b}, {b, b}} {
		if err := st.ReplaceSource(context.Background(), "u", list); err != nil {
			t.Fatal(err)
		}
	}
	// The same outage announced twice is shown once.
	if err := st.ReplaceSource(context.Background(), "u2", []outage.Outage{b}); err != nil {
		t.Fatal(err)
	}
	if _, got := get("/v1/outages"); len(got) != 1 || got[0].Province != "B" {
		t.Errorf("got %+v, want only B", got)
	}
}

func TestSourceKeepsLastSuccessAfterFailure(t *testing.T) {
	st, _ := setup(t)
	ctx := context.Background()
	if err := st.RecordRun(ctx, outage.EDESur, at(9, 6), nil); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordRun(ctx, outage.EDESur, at(10, 6), errors.New("down")); err != nil {
		t.Fatal(err)
	}
	got, err := st.Sources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].OK || got[0].LastSuccess == nil || !got[0].LastSuccess.Equal(at(9, 6)) {
		t.Errorf("got %+v", got)
	}
}
