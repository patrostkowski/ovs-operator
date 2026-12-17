package config

import (
	"testing"

	"github.com/spf13/pflag"
)

func parse(t *testing.T, args ...string) Network {
	t.Helper()
	var n Network
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	n.BindFlags(flags)
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestArgsRoundTrip(t *testing.T) {
	n := parse(t, "--tunnel-type=vxlan", "--tunnel-key=7", "--mode=primary", "--cluster-cidr=10.244.0.0/16")
	got := parse(t, n.Args()...)

	n.TunnelPort = defaultVXLANPort
	if got != n {
		t.Errorf("got %+v, want %+v", got, n)
	}
}

func TestValidate(t *testing.T) {
	if err := parse(t).Validate(); err != nil {
		t.Errorf("defaults must be valid: %v", err)
	}
	for _, arg := range []string{
		"--bridge=", "--bridge=sixteen-chars-xx", "--tunnel-type=gre",
		"--tunnel-port=65536", "--tunnel-key=16777216", "--mtu=100", "--mode=other", "--mode=primary",
	} {
		if err := parse(t, arg).Validate(); err == nil {
			t.Errorf("expected %s to be rejected", arg)
		}
	}
}
