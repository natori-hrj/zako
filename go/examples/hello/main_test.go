package main

import (
	"testing"
	"time"
)

func TestServerConfiguration(t *testing.T) {
	server := newServer()

	if got, want := server.Addr, "127.0.0.1:3000"; got != want {
		t.Errorf("Addr = %q, want %q", got, want)
	}
	if got, want := server.ReadHeaderTimeout, 5*time.Second; got != want {
		t.Errorf("ReadHeaderTimeout = %v, want %v", got, want)
	}
	if got, want := server.ReadTimeout, 10*time.Second; got != want {
		t.Errorf("ReadTimeout = %v, want %v", got, want)
	}
	if got, want := server.WriteTimeout, 10*time.Second; got != want {
		t.Errorf("WriteTimeout = %v, want %v", got, want)
	}
	if got, want := server.IdleTimeout, 60*time.Second; got != want {
		t.Errorf("IdleTimeout = %v, want %v", got, want)
	}
	if got, want := server.MaxHeaderBytes, 1<<20; got != want {
		t.Errorf("MaxHeaderBytes = %d, want %d", got, want)
	}
}
