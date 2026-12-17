package agent

import (
	"net"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestOVSDBCheck(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "db.sock")
	check := OVSDBCheck(socket)
	req := httptest.NewRequest("GET", "/readyz", nil)

	if err := check(req); err == nil {
		t.Fatal("expected an error while the socket does not exist")
	}

	listener, err := net.Listen(networkUnix, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	if err := check(req); err != nil {
		t.Fatalf("expected success with a listening socket, got %v", err)
	}
}
