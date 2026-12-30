// Package outage defines the scheduled-outage model shared by the scrapers,
// the store and the HTTP API.
package outage

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Location is Dominican Republic time. The country does not observe DST, so a
// fixed zone is exact and avoids depending on the host's tz database.
var Location = time.FixedZone("AST", -4*60*60)

// Distribution companies.
const (
	EDENorte = "EDENorte"
	EDESur   = "EDESur"
	EDEEste  = "EDEEste"
)

// Outage is one scheduled interruption as announced by a distributor.
type Outage struct {
	ID           string    `json:"id"`
	Company      string    `json:"company"`
	Province     string    `json:"province"`
	Municipality string    `json:"municipality,omitempty"`
	Circuit      string    `json:"circuit,omitempty"`
	Sectors      []string  `json:"sectors"`
	Reason       string    `json:"reason,omitempty"`
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	SourceURL    string    `json:"sourceUrl"`
}

// Key returns a stable ID, so scraping the same announcement twice does not
// create a second outage.
func (o Outage) Key() string {
	h := sha256.Sum256([]byte(strings.Join([]string{
		o.Company, Fold(o.Province), Fold(o.Municipality), Fold(o.Circuit),
		Fold(strings.Join(o.Sectors, ",")),
		o.Start.UTC().Format(time.RFC3339), o.End.UTC().Format(time.RFC3339),
	}, "|")))
	return hex.EncodeToString(h[:8])
}

// Fold lowercases s, strips accents and collapses whitespace, so that
// "Cristo  Réy" and "cristo rey" compare equal.
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.Join(strings.Fields(strings.ToLower(out)), " ")
}

// SplitSectors turns "A, B y C." style lists into clean, unique names. It only
// splits on commas, semicolons and newlines: " y " is part of many place names.
func SplitSectors(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	seen := map[string]bool{}
	out := []string{}
	for _, p := range parts {
		p = strings.Trim(strings.Join(strings.Fields(p), " "), ".: ")
		if k := Fold(p); p != "" && !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}
