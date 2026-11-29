package observability

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPMetricsSeparateStatusCodes(t *testing.T) {
	metrics := New()
	const route = "PUT /products/{id}"

	for _, status := range []int{http.StatusOK, http.StatusConflict, 0, http.StatusInternalServerError} {
		mux := http.NewServeMux()
		mux.HandleFunc(route, func(w http.ResponseWriter, _ *http.Request) {
			if status != 0 {
				w.WriteHeader(status)
			}
		})
		response := httptest.NewRecorder()
		metrics.HttpMiddleware(mux).ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/products/3", nil))

		wantStatus := status
		if wantStatus == 0 {
			wantStatus = http.StatusOK
		}
		if response.Code != wantStatus {
			t.Fatalf("response status = %d, want %d", response.Code, wantStatus)
		}
	}

	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want %d", response.Code, http.StatusOK)
	}

	for status, count := range map[string]int{"200": 2, "409": 1, "500": 1} {
		for _, name := range []string{"http_requests_total", "http_request_duration_seconds_count"} {
			want := fmt.Sprintf("%s{method=%q,route=%q,status=%q} %d\n", name, http.MethodPut, route, status, count)
			if !strings.Contains(response.Body.String(), want) {
				t.Errorf("metrics response is missing %q; body:\n%s", want, response.Body.String())
			}
		}
	}
}
