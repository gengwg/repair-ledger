package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthSecurityHeaders(t *testing.T) {
	handler := withHealth(http.NotFoundHandler())
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(method, "/health", nil))
			if !strings.Contains(rr.Header().Get("Content-Security-Policy"), "default-src 'self'") {
				t.Fatal("missing content security policy")
			}
			if rr.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("missing referrer policy")
			}
			if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("missing nosniff")
			}
		})
	}
}

func TestValidateListenAddressRequiresLoopback(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		if err := validateListenAddress(address); err != nil {
			t.Errorf("%q rejected: %v", address, err)
		}
	}
	for _, address := range []string{"0.0.0.0:8080", ":8080", "192.0.2.10:8080", "example.com:8080", "not-an-address"} {
		if err := validateListenAddress(address); err == nil {
			t.Errorf("%q accepted, want loopback rejection", address)
		}
	}
}
