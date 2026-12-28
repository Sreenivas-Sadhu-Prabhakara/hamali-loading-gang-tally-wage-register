package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	clock := func() time.Time { return time.Date(2026, 12, 29, 18, 0, 0, 0, time.Local) }
	return NewServer(store, ui, clock), path
}

func call(t *testing.T, s *Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func ok(t *testing.T, s *Server, method, path string, body any) map[string]any {
	t.Helper()
	code, out := call(t, s, method, path, body)
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, out["error"])
	}
	return out
}

// The main job end to end over HTTP: set up, log a job, see the sheet, post it,
// and read it back after a restart from the file.
func TestHTTPJobToPaymentSurvivesRestart(t *testing.T) {
	s, path := testServer(t)
	gang := int(ok(t, s, "POST", "/api/gang", map[string]any{"name": "Gang A", "board": "Test Board"})["seq"].(float64))
	a := int(ok(t, s, "POST", "/api/hamal", map[string]any{"name": "Ram", "gang": gang})["seq"].(float64))
	b := int(ok(t, s, "POST", "/api/hamal", map[string]any{"name": "Shyam", "gang": gang})["seq"].(float64))
	rate := int(ok(t, s, "POST", "/api/rate", map[string]any{"work": "Unload rice 25 kg", "unit": "bag", "rate": "3.50", "from": "2026-12-01"})["seq"].(float64))
	ok(t, s, "POST", "/api/setting", map[string]any{"key": "min_daily_wage", "value": "500", "from": "2026-12-01", "source": "test"})
	ok(t, s, "POST", "/api/setting", map[string]any{"key": "levy_bp", "board": "Test Board", "value": "20", "from": "2026-12-01", "source": "test"})

	code, out := call(t, s, "POST", "/api/job", map[string]any{"date": "2026-12-29", "gang": gang, "truck": "mh 12 ab 1", "direction": "unload", "rateId": rate, "qty": "1,0", "members": []int{a, b}})
	if code == http.StatusOK || !strings.Contains(out["error"].(string), "comma") {
		t.Fatalf("1,0 bags accepted: %v", out)
	}
	ok(t, s, "POST", "/api/job", map[string]any{"date": "2026-12-29", "gang": gang, "truck": "mh 12 ab 1", "direction": "unload", "rateId": rate, "qty": "1,000", "members": []int{a, b}})

	sheet := ok(t, s, "GET", "/api/sheet?gang="+itoa(gang)+"&through=2026-12-29&paidOn=2026-12-29", nil)
	if sheet["gross"].(float64) != 350000 || sheet["levy"].(float64) != 70000 || len(sheet["blockers"].([]any)) != 0 {
		t.Fatalf("sheet %v", sheet)
	}
	pay := map[string]any{"gang": gang, "through": "2026-12-29", "paidOn": "2026-12-29", "confirmedBy": "Owner", "seenGross": sheet["gross"], "seenNet": sheet["net"]}
	if code, _ := call(t, s, "POST", "/api/pay", pay); code == http.StatusOK {
		t.Fatal("posted without the checked box")
	}
	pay["checked"] = true
	ok(t, s, "POST", "/api/pay", pay)

	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	again := NewServer(store, ui, s.now)
	st := ok(t, again, "GET", "/api/state", nil)
	if len(st["payments"].([]any)) != 1 || !st["chain"].(map[string]any)["ok"].(bool) {
		t.Fatalf("after restart %v", st["payments"])
	}
	rec := httptest.NewRecorder()
	again.ServeHTTP(rec, httptest.NewRequest("GET", "/api/register.csv", nil))
	if !strings.Contains(rec.Body.String(), "OWN layout") || !strings.Contains(rec.Body.String(), "1750.00") || strings.Contains(rec.Header().Get("Content-Disposition"), "Ram") {
		t.Fatalf("csv %s", rec.Body.String())
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
}

func TestRateChangeOverHTTPAsksFirst(t *testing.T) {
	s, _ := testServer(t)
	gang := int(ok(t, s, "POST", "/api/gang", map[string]any{"name": "G"})["seq"].(float64))
	a := int(ok(t, s, "POST", "/api/hamal", map[string]any{"name": "Ram", "gang": gang})["seq"].(float64))
	ok(t, s, "POST", "/api/job", map[string]any{"date": "2026-12-29", "gang": gang, "truck": "T", "direction": "load", "work": "Load cement", "unit": "bag", "rate": "2", "qty": "100", "members": []int{a}})
	code, out := call(t, s, "POST", "/api/rate", map[string]any{"work": "load cement", "unit": "bag", "rate": "2.50", "from": "2026-12-01"})
	if code != http.StatusConflict || len(out["affected"].([]any)) != 1 {
		t.Fatalf("%d %v", code, out)
	}
}

func TestUnknownFieldsAreRefused(t *testing.T) {
	s, _ := testServer(t)
	if code, _ := call(t, s, "POST", "/api/gang", map[string]any{"name": "G", "levy": 5}); code != http.StatusBadRequest {
		t.Fatal("unknown field accepted")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
