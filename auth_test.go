package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 2026-12-10 S20: the token is only read from the header, never from the query string.
func TestWithAuthHeaderOnly(t *testing.T) {
	ok := withAuth("secret-token", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	cases := []struct {
		name   string
		header string
		query  string
		want   int
	}{
		{"header", "secret-token", "", 204},
		{"query fallback refused", "", "?token=secret-token", 401},
		{"wrong", "secret-tokeN", "", 401},
		{"prefix", "secret", "", 401},
		{"empty", "", "", 401},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/search"+c.query, nil)
		if c.header != "" {
			req.Header.Set("X-Neko-Token", c.header)
		}
		rec := httptest.NewRecorder()
		ok(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, rec.Code, c.want)
		}
	}
}
