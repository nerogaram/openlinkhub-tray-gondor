package common

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoadDataFromBackend(t *testing.T) {
	t.Run("valid 200 response with DPI and battery", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/systray" {
				t.Errorf("unexpected path %q", r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"status":1,"data":{"cpu_temp":"40 °C","gpu_temp":"45 °C","battery":{"M1":{"Device":"DARK CORE PRO","Level":85,"DeviceType":1}},"dpi":{"DARK CORE PRO":780}}}`))
		}))
		defer srv.Close()

		BackendAddr = strings.TrimPrefix(srv.URL, "http://")
		resp, err := LoadDataFromBackend()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Data.Dpi["DARK CORE PRO"] != 780 {
			t.Fatalf("expected DPI 780, got %d", resp.Data.Dpi["DARK CORE PRO"])
		}
		if resp.Data.Battery["M1"].Level != 85 {
			t.Fatalf("expected battery 85, got %d", resp.Data.Battery["M1"].Level)
		}
	})

	t.Run("non-200 status returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		BackendAddr = strings.TrimPrefix(srv.URL, "http://")
		if _, err := LoadDataFromBackend(); err == nil {
			t.Fatal("expected error for HTTP 500 response")
		}
	})

	t.Run("malformed JSON returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{not-json"))
		}))
		defer srv.Close()

		BackendAddr = strings.TrimPrefix(srv.URL, "http://")
		if _, err := LoadDataFromBackend(); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
	})
}
