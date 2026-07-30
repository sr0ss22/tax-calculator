package estimate

import (
	"context"
	"math"
	"strings"
	"testing"
)

func approxEq(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func newEstimator(t *testing.T) *Estimator {
	t.Helper()
	e, err := New("") // no TaxJar; US relies on rate override
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return e
}

func TestEstimate_TexasTHD_Blended_WithOverride(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		Channel:      "THD",
		State:        "TX",
		Zip:          "78664",
		RateOverride: 0.0825,
		Lines: []Line{
			{Name: "Blinds", Category: "blinds", Amount: 1500},
			{Name: "Shutters", Category: "shutters", Amount: 2000},
		},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if got.Country != "US" || got.State != "Texas" {
		t.Errorf("country/state = %q/%q, want US/Texas", got.Country, got.State)
	}
	// TX THD: blinds taxable, shutters exempt.
	if !approxEq(got.TaxableBase, 1500) {
		t.Errorf("TaxableBase = %v, want 1500", got.TaxableBase)
	}
	if !approxEq(got.TotalTax, 1500*0.0825) {
		t.Errorf("TotalTax = %v, want %v", got.TotalTax, 1500*0.0825)
	}
	if !got.Blended {
		t.Errorf("Blended = false, want true for THD blinds+shutters in Texas")
	}
	if !got.RateOverridden {
		t.Errorf("RateOverridden = false, want true")
	}
}

func TestEstimate_FallsBackToStateAverage(t *testing.T) {
	e := newEstimator(t)
	// No override and no TaxJar token -> the static TX state average combined rate.
	got, err := e.Estimate(context.Background(), Request{
		State: "TX",
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(got.CombinedRate, 0.0820) {
		t.Errorf("CombinedRate = %v, want 0.0820 (TX state average)", got.CombinedRate)
	}
	if !approxEq(got.TotalTax, 82) {
		t.Errorf("TotalTax = %v, want 82 (1000 * 0.0820)", got.TotalTax)
	}
	if !got.RateEstimated {
		t.Errorf("RateEstimated = false, want true for a state-average estimate")
	}
	found := false
	for _, w := range got.Warnings {
		if strings.Contains(w, "state average") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a state-average warning, got %v", got.Warnings)
	}
}

// TestEstimate_BoundaryRisk_SpecialDistrict covers ZIP 80116 (Sedalia, CO): the
// ZIP-table rate carries a special-district component with NO city component.
// Before RateBoundaryRisk considered specialRate, this case produced a flat,
// unflagged 5% even though part of that rate (a special district) may not
// apply to every address in the ZIP - the same kind of within-ZIP uncertainty
// a city tax creates, just from a different column.
func TestEstimate_BoundaryRisk_SpecialDistrict(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "CO", Zip: "80116",
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(got.CombinedRate, 0.05) {
		t.Errorf("CombinedRate = %v, want 0.05 (80116 ZIP-table rate)", got.CombinedRate)
	}
	if !got.RateBoundaryRisk {
		t.Errorf("RateBoundaryRisk = false, want true (80116 carries a special-district component)")
	}
	if got.RateCityRate != 0 {
		t.Errorf("RateCityRate = %v, want 0 (80116's boundary risk is special-district, not city)", got.RateCityRate)
	}
	if !approxEq(got.RateSpecialRate, 0.011) {
		t.Errorf("RateSpecialRate = %v, want 0.011", got.RateSpecialRate)
	}
}

// TestEstimate_BoundaryRisk_CityOnly is a real city-tax boundary case with no
// special-district component (ZIP 05001, Hartford VT): confirms adding
// RateSpecialRate did not disturb the pre-existing city-only path.
func TestEstimate_BoundaryRisk_CityOnly(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "VT", Zip: "05001",
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !got.RateBoundaryRisk {
		t.Errorf("RateBoundaryRisk = false, want true (05001 carries a city component)")
	}
	if got.RateCityRate <= 0 {
		t.Errorf("RateCityRate = %v, want > 0", got.RateCityRate)
	}
	if got.RateSpecialRate != 0 {
		t.Errorf("RateSpecialRate = %v, want 0 for this ZIP", got.RateSpecialRate)
	}
}

// TestEstimate_ZipStateMismatch replicates the real beta-test row that started
// this feature: ZIP 83223 was entered against a Wisconsin order, but 83223 is
// actually in Idaho (Bear Lake County) - so Brite computed Wisconsin tax for an
// Idaho address. This is a data-entry bug on the input, not a rate bug: the
// engine can't know the customer's real state, but it CAN tell you the ZIP and
// the selected state disagree.
func TestEstimate_ZipStateMismatch(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "WI", Zip: "83223", RateOverride: 0.06,
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !got.ZipStateMismatch {
		t.Errorf("ZipStateMismatch = false, want true (83223 is Idaho, not Wisconsin)")
	}
	if got.ZipState != "Idaho" {
		t.Errorf("ZipState = %q, want Idaho", got.ZipState)
	}
	found := false
	for _, w := range got.Warnings {
		if strings.Contains(w, "Idaho") && strings.Contains(w, "83223") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a ZIP/state mismatch warning naming Idaho and 83223, got %v", got.Warnings)
	}
}

// TestEstimate_ZipStateMatch confirms a consistent ZIP/state pair is NOT
// flagged - the mismatch check must not cry wolf on ordinary correct input.
func TestEstimate_ZipStateMatch(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "IL", Zip: "60107", RateOverride: 0.1075,
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if got.ZipStateMismatch {
		t.Errorf("ZipStateMismatch = true, want false (60107 is Illinois, matches the request)")
	}
	if got.ZipState != "Illinois" {
		t.Errorf("ZipState = %q, want Illinois", got.ZipState)
	}
}

func TestEstimate_CanadaOntario(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "Ontario",
		Lines: []Line{
			{Name: "Blinds", Category: "blinds", Amount: 1000},
			{Name: "Drapes", Category: "draperies", Amount: 1000},
		},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if got.Country != "Canada" || got.State != "Ontario" {
		t.Errorf("country/state = %q/%q, want Canada/Ontario", got.Country, got.State)
	}
	if !approxEq(got.TotalTax, 2000*0.13) {
		t.Errorf("TotalTax = %v, want %v (Ontario 13%%)", got.TotalTax, 2000*0.13)
	}
	if !approxEq(got.CombinedRate, 0.13) {
		t.Errorf("effective rate = %v, want 0.13", got.CombinedRate)
	}
}

func TestEstimate_CanadaBC_DraperyException(t *testing.T) {
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		State: "BC",
		Lines: []Line{
			{Name: "Blinds", Category: "blinds", Amount: 1000},    // 5%
			{Name: "Drapes", Category: "draperies", Amount: 1000}, // 12%
		},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	// 1000*0.05 + 1000*0.12 = 170; effective 170/2000 = 0.085.
	if !approxEq(got.TotalTax, 170) {
		t.Errorf("TotalTax = %v, want 170 (BC drapery 12%%, blinds 5%%)", got.TotalTax)
	}
	if !approxEq(got.CombinedRate, 0.085) {
		t.Errorf("effective rate = %v, want 0.085 (blended), not a flat 5%%", got.CombinedRate)
	}
}

func TestEstimate_ServiceCall_CaliforniaTHD(t *testing.T) {
	e := newEstimator(t)
	// New job: THD California blinds are exempt.
	nj, err := e.Estimate(context.Background(), Request{
		Channel: "THD", State: "CA", RateOverride: 0.09,
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if nj.TaxableBase != 0 {
		t.Errorf("new-job CA THD blinds TaxableBase = %v, want 0 (exempt)", nj.TaxableBase)
	}
	// Service call: the same line becomes taxable per the THD service-call chart.
	conv, err := e.Estimate(context.Background(), Request{
		Channel: "THD", State: "CA", RateOverride: 0.09, Transaction: "service_call",
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(conv.TaxableBase, 1000) {
		t.Errorf("service-call CA THD blinds TaxableBase = %v, want 1000", conv.TaxableBase)
	}
	if !approxEq(conv.TotalTax, 90) {
		t.Errorf("service-call CA THD blinds TotalTax = %v, want 90 (1000 * 0.09)", conv.TotalTax)
	}
}

func TestEstimate_BJsChannel(t *testing.T) {
	e := newEstimator(t)
	// BJ's Virginia is exempt.
	va, err := e.Estimate(context.Background(), Request{
		Channel: "bjs", State: "VA", RateOverride: 0.053,
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if va.TaxableBase != 0 {
		t.Errorf("BJ's VA blinds TaxableBase = %v, want 0 (exempt)", va.TaxableBase)
	}
	// BJ's Connecticut is taxable.
	ct, err := e.Estimate(context.Background(), Request{
		Channel: "bjs", State: "CT", RateOverride: 0.0635,
		Lines: []Line{{Name: "Blinds", Category: "blinds", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(ct.TaxableBase, 1000) {
		t.Errorf("BJ's CT blinds TaxableBase = %v, want 1000 (taxable)", ct.TaxableBase)
	}
}

func TestEstimate_Warranty(t *testing.T) {
	e := newEstimator(t)
	// Warranty shutters in California are taxable (the service-call chart exempts them).
	ca, err := e.Estimate(context.Background(), Request{
		Transaction: "warranty", State: "CA", RateOverride: 0.09,
		Lines: []Line{{Name: "Shutters", Category: "shutters", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(ca.TaxableBase, 1000) {
		t.Errorf("warranty CA shutters TaxableBase = %v, want 1000 (taxable under warranty)", ca.TaxableBase)
	}
	// Illinois warranty uses the flat 6.25% state-only override, not the combined
	// rate, and only draperies are taxable there.
	il, err := e.Estimate(context.Background(), Request{
		Transaction: "warranty", State: "Illinois",
		Lines: []Line{{Name: "Drapery", Category: "draperies", Amount: 1000}},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	if !approxEq(il.CombinedRate, 0.0625) {
		t.Errorf("warranty IL rate = %v, want 0.0625 (flat state-only override)", il.CombinedRate)
	}
	if !approxEq(il.TotalTax, 62.5) {
		t.Errorf("warranty IL drapery tax = %v, want 62.5", il.TotalTax)
	}
}

func lineByName(res Result, name string) (LineResult, bool) {
	for _, l := range res.Lines {
		if l.Name == name {
			return l, true
		}
	}
	return LineResult{}, false
}

func TestEstimate_PerCategoryInstall_Illinois(t *testing.T) {
	// Illinois (partner): drapery product AND drapery install are taxable, but
	// blinds product and blinds install are both exempt. A single lumped install
	// fee could not express this; separate per-category install lines can.
	e := newEstimator(t)
	got, err := e.Estimate(context.Background(), Request{
		Channel:      "partners",
		State:        "Illinois",
		RateOverride: 0.07,
		Lines: []Line{
			{Name: "Drapery", Category: "draperies", Amount: 1000, Kind: "product"},
			{Name: "Blinds", Category: "blinds", Amount: 1000, Kind: "product"},
			{Name: "Install Drapery", Category: "draperies", Amount: 500, Kind: "install"},
			{Name: "Install Blinds", Category: "blinds", Amount: 500, Kind: "install"},
		},
	})
	if err != nil {
		t.Fatalf("Estimate() error = %v", err)
	}
	// Taxable: drapery product 1000 + drapery install 500 = 1500; tax 1500*0.07 = 105.
	if !approxEq(got.TaxableBase, 1500) {
		t.Errorf("TaxableBase = %v, want 1500 (drapery product + drapery install)", got.TaxableBase)
	}
	if !approxEq(got.TotalTax, 105) {
		t.Errorf("TotalTax = %v, want 105", got.TotalTax)
	}
	checks := []struct {
		name        string
		wantTaxable bool
	}{
		{"Drapery", true},
		{"Blinds", false},
		{"Install Drapery", true},
		{"Install Blinds", false},
	}
	for _, c := range checks {
		l, ok := lineByName(got, c.name)
		if !ok {
			t.Fatalf("line %q missing from result", c.name)
		}
		if l.Taxable != c.wantTaxable {
			t.Errorf("line %q taxable = %v, want %v", c.name, l.Taxable, c.wantTaxable)
		}
	}
}

func TestEstimate_ConsultationLineRejected(t *testing.T) {
	// The Design Consultation Fee was removed (RDIS-135): a "consult" line is no
	// longer a recognized kind and is rejected like any other unknown kind.
	e := newEstimator(t)
	_, err := e.Estimate(context.Background(), Request{
		Channel:      "partners",
		State:        "New York",
		RateOverride: 0.08,
		Lines:        []Line{{Name: "Design consultation", Kind: "consult", Amount: 100}},
	})
	if err == nil {
		t.Errorf("Estimate() error = nil, want an error for the removed consult kind")
	}
}

func TestEstimate_UnknownKind_Errors(t *testing.T) {
	e := newEstimator(t)
	_, err := e.Estimate(context.Background(), Request{
		State: "TX",
		Lines: []Line{{Name: "X", Category: "blinds", Amount: 1, Kind: "warranty"}},
	})
	if err == nil {
		t.Errorf("Estimate() error = nil, want an error for an unknown kind")
	}
}

func TestEstimate_Errors(t *testing.T) {
	e := newEstimator(t)
	tests := []struct {
		name string
		req  Request
	}{
		{"no state", Request{Lines: []Line{{Name: "B", Category: "blinds", Amount: 1}}}},
		{"no lines", Request{State: "TX"}},
		{"empty name", Request{State: "TX", Lines: []Line{{Name: "", Category: "blinds", Amount: 1}}}},
		{"negative amount", Request{State: "TX", Lines: []Line{{Name: "B", Category: "blinds", Amount: -1}}}},
		{"unknown category", Request{State: "TX", Lines: []Line{{Name: "B", Category: "rugs", Amount: 1}}}},
		{"negative override", Request{State: "TX", RateOverride: -0.01, Lines: []Line{{Name: "B", Category: "blinds", Amount: 1}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := e.Estimate(context.Background(), tt.req); err == nil {
				t.Errorf("Estimate() error = nil, want an error for %q", tt.name)
			}
		})
	}
}
