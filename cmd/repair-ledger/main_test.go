package main

import "testing"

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
