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

package hostnet

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/patrostkowski/ovs-operator/internal/cni"
)

var testNetwork = Network{Bridge: "br-ovs", ClusterCIDR: netip.MustParsePrefix("10.244.0.0/16"), MTU: 1450}

func TestAddressPlan(t *testing.T) {
	got, err := newAddressPlan(testNetwork.ClusterCIDR, "10.244.1.0/24")
	if err != nil {
		t.Fatal(err)
	}
	want := addressPlan{
		gateway:  netip.MustParsePrefix("10.244.1.1/16"),
		firstPod: netip.MustParseAddr("10.244.1.2"),
		lastPod:  netip.MustParseAddr("10.244.1.254"),
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	for _, podCIDR := range []string{"", "nonsense", "10.0.0.0/24", "10.0.0.0/8", "10.244.1.0/30", "fd00::/64"} {
		if _, err := newAddressPlan(testNetwork.ClusterCIDR, podCIDR); err == nil {
			t.Errorf("expected podCIDR %q to be rejected", podCIDR)
		}
	}
}

func TestWriteConfListWaitsForPlugin(t *testing.T) {
	confDir, binDir := t.TempDir(), t.TempDir()
	plan, err := newAddressPlan(testNetwork.ClusterCIDR, "10.244.1.0/24")
	if err != nil {
		t.Fatal(err)
	}

	if err := testNetwork.writeConfList(confDir, binDir, plan); !errors.Is(err, ErrNotReady) {
		t.Fatalf("expected ErrNotReady without the ovs plugin, got %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, cni.TypeOVS), nil, executableMode); err != nil {
		t.Fatal(err)
	}
	if err := testNetwork.writeConfList(confDir, binDir, plan); err != nil {
		t.Fatal(err)
	}

	files, err := os.ReadDir(confDir)
	if err != nil || len(files) != 1 || files[0].Name() != confListFile {
		t.Fatalf("unexpected files %v, %v", files, err)
	}
	data, err := os.ReadFile(filepath.Join(confDir, confListFile))
	if err != nil {
		t.Fatal(err)
	}
	var got cni.ConfList[cni.OVS[cni.HostLocal]]
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := cni.Range{
		Subnet: "10.244.0.0/16", RangeStart: "10.244.1.2", RangeEnd: "10.244.1.254", Gateway: "10.244.1.1",
	}
	if r := got.Plugins[0].IPAM.Ranges[0][0]; r != want {
		t.Errorf("range = %+v, want %+v", r, want)
	}
}

func TestInstallPluginsKeepsExisting(t *testing.T) {
	source, bin := t.TempDir(), t.TempDir()
	for _, f := range []struct{ path, data string }{
		{filepath.Join(source, cni.TypeHostLocal), "ours"},
		{filepath.Join(source, cni.TypeLoopback), "ours"},
		{filepath.Join(bin, cni.TypeLoopback), "theirs"},
	} {
		if err := os.WriteFile(f.path, []byte(f.data), executableMode); err != nil {
			t.Fatal(err)
		}
	}
	if err := installPlugins(source, bin); err != nil {
		t.Fatal(err)
	}
	for plugin, want := range map[string]string{cni.TypeHostLocal: "ours", cni.TypeLoopback: "theirs"} {
		if got, err := os.ReadFile(filepath.Join(bin, plugin)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", plugin, got, err, want)
		}
	}
}
