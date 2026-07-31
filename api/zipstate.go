// Package handler also serves GET /api/zip-state, which resolves a US ZIP to
// its actual state using the same embedded Avalara table the rate lookup
// uses (real USPS-derived data, not a guess). The front end calls this as the
// rep types a ZIP so the State dropdown auto-corrects to match - the ZIP is
// the more objective, harder-to-fat-finger signal (it's usually copied
// straight off paperwork), so it drives the state rather than the other way
// around. This is also the fix for the class of bug that started this: a
// beta-test order with State=Wisconsin and Zip=83223, when 83223 is actually
// in Idaho - Brite silently computed Wisconsin tax for an Idaho address.
package handler

import (
	"encoding/json"
	"net/http"

	"github.com/sr0ss22/tax-calculator/estimate"
)

// ZipState is the Vercel entrypoint for /api/zip-state?zip=60107.
func ZipState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	zip := r.URL.Query().Get("zip")
	code, name, ok := estimate.ZipState(zip)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"zip":       zip,
		"state":     code,
		"stateName": name,
		"found":     ok,
	})
}
