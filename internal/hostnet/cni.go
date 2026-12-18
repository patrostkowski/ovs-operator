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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/patrostkowski/ovs-operator/internal/cni"
)

const (
	confListFile = "10-ovs.conflist"
	networkName  = "ovs"
	defaultRoute = "0.0.0.0/0"

	// ipamDataDir is cleared on reboot, like the pods that hold the addresses.
	ipamDataDir = "/var/run/ovs-operator/ipam"

	tempSuffix = ".ovs-operator-tmp"

	configMode     fs.FileMode = 0o644
	executableMode fs.FileMode = 0o755
)

// installPlugins adds plugins the node lacks, and keeps those it already has.
func installPlugins(sourceDir, binDir string) error {
	for _, plugin := range []string{cni.TypeHostLocal, cni.TypeLoopback} {
		target := filepath.Join(binDir, plugin)
		_, err := os.Stat(target)
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("check cni plugin: %w", err)
		}
		data, err := os.ReadFile(filepath.Join(sourceDir, plugin))
		if err != nil {
			return fmt.Errorf("read cni plugin: %w", err)
		}
		if err := writeAtomic(target, data, executableMode); err != nil {
			return err
		}
	}
	return nil
}

func (n Network) confList(addresses addressPlan) ([]byte, error) {
	return json.MarshalIndent(cni.ConfList[cni.OVS[cni.HostLocal]]{
		CNIVersion: cni.Version,
		Name:       networkName,
		Plugins: []cni.OVS[cni.HostLocal]{{
			Type:   cni.TypeOVS,
			Bridge: n.Bridge,
			MTU:    n.MTU,
			IPAM: cni.HostLocal{
				Type:    cni.TypeHostLocal,
				DataDir: ipamDataDir,
				Ranges: [][]cni.Range{{{
					Subnet:     n.ClusterCIDR.String(),
					RangeStart: addresses.firstPod.String(),
					RangeEnd:   addresses.lastPod.String(),
					Gateway:    addresses.gateway.Addr().String(),
				}}},
				Routes: []cni.Route{{Dst: defaultRoute}},
			},
		}},
	}, "", "  ")
}

// writeConfList makes the node Ready, so it waits for the ovs plugin that ovs-cni installs.
func (n Network) writeConfList(confDir, binDir string, addresses addressPlan) error {
	if _, err := os.Stat(filepath.Join(binDir, cni.TypeOVS)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("cni plugin %s: %w", cni.TypeOVS, ErrNotReady)
		}
		return fmt.Errorf("check cni plugin: %w", err)
	}

	desired, err := n.confList(addresses)
	if err != nil {
		return fmt.Errorf("marshal cni config: %w", err)
	}
	path := filepath.Join(confDir, confListFile)
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read cni config: %w", err)
	}
	if bytes.Equal(current, desired) {
		return nil
	}
	return writeAtomic(path, desired, configMode)
}

// writeAtomic never exposes a partly written file to the container runtime.
func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	temp := path + tempSuffix
	if err := os.WriteFile(temp, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
