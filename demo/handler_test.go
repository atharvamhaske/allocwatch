package demo

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEncode(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/encode", nil)
	rr := httptest.NewRecorder()
	Encode(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if rr.Body.Len() == 0 {
		t.Fatal("empty body")
	}
}

func BenchmarkEncode(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/encode", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rr := httptest.NewRecorder()
		Encode(rr, req)
	}
}
