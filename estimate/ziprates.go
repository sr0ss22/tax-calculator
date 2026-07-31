package estimate

import (
	"embed"
	"encoding/csv"
	"io"
	"io/fs"
	"strconv"
	"strings"

	"github.com/sr0ss22/tax-calculator/taxestimate"
)

// rateDataFS holds the Avalara monthly ZIP rate tables. Drop the free per-state
// CSV downloads (https://www.avalara.com/taxrates/en/download-tax-tables.html)
// into estimate/ratedata/ and they are embedded at build time. The directory is
// embedded whole so the build works even before any CSV is added; non-CSV files
// (the README) are ignored at load time.
//
//go:embed ratedata
var rateDataFS embed.FS

// zipRate is one ZIP's combined rate plus its Avalara tax-region label.
type zipRate struct {
	combined float64 // combined state+local rate as a fraction (0.0825 = 8.25%)
	region   string  // TaxRegionName, for display/provenance
	cityRate float64 // city-tax component; >0 means the ZIP may cross a city boundary (rate uncertain)
	// specialRate is the special-district-tax component (transit, cultural,
	// tourism, fire, local improvement districts, etc.). Like cityRate, >0 means
	// part of the combined rate may not apply to every address in the ZIP - these
	// districts routinely have boundaries that don't align with city limits (for
	// example a Colorado ZIP with EstimatedCityRate=0 can still carry a special
	// district that only covers part of the ZIP). Tracked separately from cityRate
	// because summing the two is not always correct: some special components (for
	// example Illinois' RTA transit tax) apply uniformly across a whole county
	// regardless of city limits, so blending them into one "outside the
	// boundary" figure would be wrong for those cases.
	specialRate float64
	// state is the USPS two-letter code for the ZIP, straight from Avalara's own
	// State column (not parsed out of the display-oriented region text). It's the
	// authoritative "what state is this ZIP actually in" signal used to catch a
	// mismatched State/ZIP pair entered on a quote (for example a real ZIP
	// combined with the wrong state selected in the form).
	state string
}

// zipRates is the loaded ZIP -> rate table, built once at startup. Empty when no
// Avalara CSV has been added, in which case lookups miss and the estimator falls
// back to the per-state average.
var zipRates = loadZipRates()

func loadZipRates() map[string]zipRate {
	out := map[string]zipRate{}
	entries, err := fs.ReadDir(rateDataFS, "ratedata")
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".csv") {
			continue
		}
		f, err := rateDataFS.Open("ratedata/" + e.Name())
		if err != nil {
			continue
		}
		parseAvalaraCSV(f, out)
		_ = f.Close()
	}
	return out
}

// parseAvalaraCSV reads an Avalara "sales tax rates by ZIP" CSV into out. It maps
// columns by header name (tolerant of spacing/case), so the standard export
// (State, ZipCode, TaxRegionName, EstimatedCombinedRate, StateRate,
// EstimatedCountyRate, EstimatedCityRate, EstimatedSpecialRate, RiskLevel) loads
// without configuration. The first row seen for a ZIP wins.
func parseAvalaraCSV(r io.Reader, out map[string]zipRate) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1 // tolerate ragged rows
	header, err := cr.Read()
	if err != nil {
		return
	}
	col := func(names ...string) int {
		for i, h := range header {
			hn := normHeader(h)
			for _, n := range names {
				if hn == n {
					return i
				}
			}
		}
		return -1
	}
	zi := col("zipcode", "zip", "postalcode")
	ri := col("estimatedcombinedrate", "combinedrate", "taxrate", "totalsalestaxrate")
	ni := col("taxregionname", "region", "county", "taxregion")
	cityi := col("estimatedcityrate", "cityrate")
	speciali := col("estimatedspecialrate", "specialrate")
	si := col("state")
	if zi < 0 || ri < 0 {
		return
	}
	for {
		rec, err := cr.Read()
		if err != nil {
			break
		}
		if zi >= len(rec) || ri >= len(rec) {
			continue
		}
		z, ok := taxestimate.NormalizeZip(rec[zi])
		if !ok {
			continue
		}
		if _, exists := out[z]; exists {
			continue // keep first occurrence
		}
		rate, ok := parseRate(rec[ri])
		if !ok {
			continue
		}
		region := ""
		if ni >= 0 && ni < len(rec) {
			region = strings.TrimSpace(rec[ni])
		}
		city := 0.0
		if cityi >= 0 && cityi < len(rec) {
			if c, ok := parseRate(rec[cityi]); ok {
				city = c
			}
		}
		special := 0.0
		if speciali >= 0 && speciali < len(rec) {
			if s, ok := parseRate(rec[speciali]); ok {
				special = s
			}
		}
		state := ""
		if si >= 0 && si < len(rec) {
			state = strings.ToUpper(strings.TrimSpace(rec[si]))
		}
		out[z] = zipRate{combined: rate, region: region, cityRate: city, specialRate: special, state: state}
	}
}

// normHeader lowercases a header and strips everything but letters and digits so
// "Estimated Combined Rate", "EstimatedCombinedRate", and "estimated_combined_rate"
// all compare equal.
func normHeader(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(h)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// parseRate parses a rate cell as a fraction. Avalara exports fractions (0.06),
// but a value > 1 is treated as a percent (6 -> 0.06) and a trailing % is allowed.
func parseRate(s string) (float64, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	if v > 1 {
		v /= 100
	}
	return v, true
}

// zipRateFor returns the combined rate for a raw ZIP from the Avalara table.
func zipRateFor(rawZip string) (zipRate, bool) {
	z, ok := taxestimate.NormalizeZip(rawZip)
	if !ok {
		return zipRate{}, false
	}
	zr, ok := zipRates[z]
	return zr, ok
}

// ZipState resolves a raw US ZIP to the state it's actually in, using the same
// Avalara table the rate lookup uses (real USPS-derived data covering all
// 40,000+ US ZIPs - the same source, so "the ZIP resolves to a different state
// than the one on the form" is an authoritative signal, not a guess). code is
// the USPS two-letter code ("IL"); name is the full state name the rest of the
// calculator uses ("Illinois"). ok is false when the ZIP is not in the table
// (invalid ZIP, or no Avalara CSV embedded) or carries no State value.
func ZipState(rawZip string) (code, name string, ok bool) {
	zr, found := zipRateFor(rawZip)
	if !found || zr.state == "" {
		return "", "", false
	}
	full, known := stateByCode[zr.state]
	if !known {
		return zr.state, "", false
	}
	return zr.state, full, true
}
