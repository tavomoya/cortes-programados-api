// Package server exposes the stored outages over a read-only JSON API.
package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
	"github.com/tavomoya/cortes-programados-api/internal/store"
)

const (
	dateLayout = "2006-01-02"
	maxDays    = 31
)

type api struct {
	st  *store.Store
	now func() time.Time
}

func New(st *store.Store, now func() time.Time) http.Handler {
	a := &api{st, now}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/outages", a.outages)
	mux.HandleFunc("GET /v1/sources", a.sources)
	return cors(mux)
}

// cors lets any site read the API: the data is public and there are no
// credentials or writes to protect.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

func (a *api) outages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	y, m, d := a.now().In(outage.Location).Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, outage.Location)
	if v := q.Get("from"); v != "" {
		t, err := time.ParseInLocation(dateLayout, v, outage.Location)
		if err != nil {
			writeError(w, http.StatusBadRequest, "from must be a date like 2026-01-31")
			return
		}
		from = t
	}
	to := from.AddDate(0, 0, 6)
	if v := q.Get("to"); v != "" {
		t, err := time.ParseInLocation(dateLayout, v, outage.Location)
		if err != nil {
			writeError(w, http.StatusBadRequest, "to must be a date like 2026-01-31")
			return
		}
		to = t
	}
	end := to.AddDate(0, 0, 1) // "to" is inclusive
	if !end.After(from) || end.After(from.AddDate(0, 0, maxDays)) {
		writeError(w, http.StatusBadRequest, "the range must be between 1 and 31 days")
		return
	}
	list, err := a.st.Outages(r.Context(), store.Filter{
		From: from, To: end,
		Company: q.Get("company"), Province: q.Get("province"), Query: q.Get("q"),
	})
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from.Format(dateLayout), "to": to.Format(dateLayout), "outages": list,
	})
}

func (a *api) sources(w http.ResponseWriter, r *http.Request) {
	list, err := a.st.Sources(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": list})
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write response", "error", err)
	}
}
