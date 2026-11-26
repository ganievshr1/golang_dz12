package main

import (
	"net/http/httptest"
	"testing"
)

func TestGatewayRouting(t *testing.T) {
	tests := []struct {
		method      string
		path        string
		body        string
		status      int
		contentType string
	}{
		{"GET", "/ping", "pong", 200, "text/plain; charset=utf-8"},
		{"GET", "/missing", `{"error":"not found"}` + "\n", 404, "application/json; charset=utf-8"},
		{"POST", "/ping", `{"error":"method not allowed"}` + "\n", 405, "application/json; charset=utf-8"},
	}

	for _, tc := range tests {
		w := httptest.NewRecorder()

		// Эти маршруты не обращаются к сервису.
		newHandler(nil).ServeHTTP(
			w,
			httptest.NewRequest(tc.method, tc.path, nil),
		)

		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Fatalf("%s %s: got (%d, %q), want (%d, %q)",
				tc.method, tc.path, w.Code, w.Body.String(), tc.status, tc.body)
		}

		if got := w.Header().Get("Content-Type"); got != tc.contentType {
			t.Fatalf("%s %s: Content-Type = %q, want %q", tc.method, tc.path, got, tc.contentType)
		}
	}
}
