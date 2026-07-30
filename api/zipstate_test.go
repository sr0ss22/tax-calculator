package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestZipState_Found(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/zip-state?zip=60107", nil)
	rec := httptest.NewRecorder()

	ZipState(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	out := rec.Body.String()
	if !strings.Contains(out, `"state":"IL"`) || !strings.Contains(out, `"stateName":"Illinois"`) {
		t.Errorf("expected IL/Illinois for 60107, got %s", out)
	}
	if !strings.Contains(out, `"found":true`) {
		t.Errorf("expected found:true, got %s", out)
	}
}

// TestZipState_Idaho is the exact real beta-test ZIP (83223) that was entered
// against Wisconsin on the beta spreadsheet - confirming this endpoint would
// have auto-corrected the state before the estimate ever ran.
func TestZipState_Idaho(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/zip-state?zip=83223", nil)
	rec := httptest.NewRecorder()

	ZipState(rec, req)

	out := rec.Body.String()
	if !strings.Contains(out, `"state":"ID"`) || !strings.Contains(out, `"stateName":"Idaho"`) {
		t.Errorf("expected ID/Idaho for 83223, got %s", out)
	}
}

func TestZipState_NotFound(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/zip-state?zip=00000", nil)
	rec := httptest.NewRecorder()

	ZipState(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 even when not found; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"found":false`) {
		t.Errorf("expected found:false for an unknown ZIP, got %s", rec.Body.String())
	}
}

func TestZipState_MissingParam(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/zip-state", nil)
	rec := httptest.NewRecorder()

	ZipState(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (a missing zip is just not-found, not an error)", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"found":false`) {
		t.Errorf("expected found:false for a missing zip param, got %s", rec.Body.String())
	}
}
