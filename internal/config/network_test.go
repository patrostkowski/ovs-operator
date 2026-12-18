/*
Copyright 2026 Patryk Rostkowski.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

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
