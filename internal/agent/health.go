// Package agent configures Open vSwitch on the local node.
package agent

import (
	"fmt"
	"net"
	"net/http"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/healthz"
)

const (
	networkUnix      = "unix"
	ovsdbDialTimeout = 2 * time.Second
)

// OVSDBCheck reports whether the OVSDB server accepts connections on socket.
func OVSDBCheck(socket string) healthz.Checker {
	return func(req *http.Request) error {
		dialer := net.Dialer{Timeout: ovsdbDialTimeout}
		conn, err := dialer.DialContext(req.Context(), networkUnix, socket)
		if err != nil {
			return fmt.Errorf("connect to ovsdb: %w", err)
		}
		return conn.Close()
	}
}
