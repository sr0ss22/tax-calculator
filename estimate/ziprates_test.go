package estimate

import (
	"math"
	"strings"
	"testing"
)

func TestParseAvalaraCSV(t *testing.T) {
	// Standard Avalara export header + a couple rows, plus a percent-style row and
	// a ZIP+4 to exercise normalization and the percent->fraction heuristic. 80116
	// mirrors a real case (Sedalia, CO): a nonzero special-district rate with a
	// ZERO city rate - the case the boundary-risk flag used to miss entirely.
	const sample = `State,ZipCode,TaxRegionName,EstimatedCombinedRate,StateRate,EstimatedCountyRate,EstimatedCityRate,EstimatedSpecialRate,RiskLevel
MD,21562,FROSTBURG,0.06,0.06,0,0,0,1
TX,78664,ROUND ROCK,0.0825,0.0625,0,0.01,0.01,1
NY,10001-1234,NEW YORK CITY,8.875%,0.04,0.04,0,0.00375,2
CO,80116,DOUGLAS,0.05,0.029,0.01,0,0.011,0
`
	out := map[string]zipRate{}
	parseAvalaraCSV(strings.NewReader(sample), out)

	cases := map[string]float64{"21562": 0.06, "78664": 0.0825, "10001": 0.08875, "80116": 0.05}
	for zip, want := range cases {
		zr, ok := out[zip]
		if !ok {
			t.Fatalf("zip %s not loaded", zip)
		}
		if math.Abs(zr.combined-want) > 1e-9 {
			t.Errorf("zip %s combined = %v, want %v", zip, zr.combined, want)
		}
	}
	if zr := out["78664"]; zr.region != "ROUND ROCK" {
		t.Errorf("region = %q, want ROUND ROCK", zr.region)
	}
	// City-rate component drives the boundary-risk flag.
	if zr := out["78664"]; math.Abs(zr.cityRate-0.01) > 1e-9 {
		t.Errorf("78664 cityRate = %v, want 0.01", zr.cityRate)
	}
	if zr := out["21562"]; zr.cityRate != 0 {
		t.Errorf("21562 cityRate = %v, want 0", zr.cityRate)
	}
	// Special-rate component: 80116 has no city tax but a real special-district
	// tax, and must be captured so the boundary-risk flag can catch it too.
	if zr := out["80116"]; math.Abs(zr.specialRate-0.011) > 1e-9 {
		t.Errorf("80116 specialRate = %v, want 0.011", zr.specialRate)
	}
	if zr := out["80116"]; zr.cityRate != 0 {
		t.Errorf("80116 cityRate = %v, want 0 (this ZIP's boundary risk is special-district, not city)", zr.cityRate)
	}
	if zr := out["78664"]; math.Abs(zr.specialRate-0.01) > 1e-9 {
		t.Errorf("78664 specialRate = %v, want 0.01", zr.specialRate)
	}
	// State: the authoritative ZIP -> state signal, straight from Avalara's own
	// State column, kept separate from the display-oriented region text.
	if zr := out["78664"]; zr.state != "TX" {
		t.Errorf("78664 state = %q, want TX", zr.state)
	}
	if zr := out["80116"]; zr.state != "CO" {
		t.Errorf("80116 state = %q, want CO", zr.state)
	}
}

func TestZipState(t *testing.T) {
	out := map[string]zipRate{}
	parseAvalaraCSV(strings.NewReader(`State,ZipCode,TaxRegionName,EstimatedCombinedRate
ID,83223,BEAR LAKE,0.06
`), out)
	saved := zipRates
	zipRates = out
	defer func() { zipRates = saved }()

	code, name, ok := ZipState("83223")
	if !ok || code != "ID" || name != "Idaho" {
		t.Errorf("ZipState(83223) = (%q,%q,%v), want (ID, Idaho, true)", code, name, ok)
	}
	// This is the real beta-test case: ZIP 83223 was entered on a Wisconsin
	// order. ZipState resolves the ZIP to its actual state (Idaho) regardless of
	// what the form's State field says - the caller compares the two.
	if code == "WI" {
		t.Errorf("ZipState(83223) resolved to WI - the whole point is that it must NOT, it's actually Idaho")
	}

	if _, _, ok := ZipState("00000"); ok {
		t.Errorf("ZipState(00000) ok = true, want false (not in the table)")
	}
}

// TestEmbeddedZipTable confirms the consolidated Avalara table is embedded and
// loads. Skips when no CSV is present so the suite passes before one is added.
func TestEmbeddedZipTable(t *testing.T) {
	if len(zipRates) == 0 {
		t.Skip("no Avalara ZIP table embedded (estimate/ratedata/*.csv)")
	}
	if _, ok := zipRateFor("78664"); !ok {
		t.Errorf("expected a rate for ZIP 78664; table has %d entries", len(zipRates))
	}
}

func TestParseRate(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"0.06", 0.06, true},
		{"6", 0.06, true},
		{"6%", 0.06, true},
		{"0.08250", 0.0825, true},
		{"", 0, false},
		{"n/a", 0, false},
	}
	for _, c := range cases {
		got, ok := parseRate(c.in)
		if ok != c.ok || (ok && math.Abs(got-c.want) > 1e-9) {
			t.Errorf("parseRate(%q) = (%v,%v), want (%v,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}
