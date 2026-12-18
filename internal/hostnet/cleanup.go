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
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/google/nftables"

	"github.com/patrostkowski/ovs-operator/internal/cni"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

// Cleanup removes the CNI config first, so no new pod starts on a network that goes away.
func (n Network) Cleanup() error {
	if err := removeConfList(cni.ConfDir); err != nil {
		return err
	}

	conn, err := nftables.New()
	if err != nil {
		return fmt.Errorf("open nftables: %w", err)
	}
	table := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: meta.OperatorName}
	// Adding first makes the delete succeed when the table does not exist.
	conn.AddTable(table)
	conn.DelTable(table)
	if err := conn.Flush(); err != nil {
		return fmt.Errorf("remove nat rules: %w", err)
	}
	return nil
}

func removeConfList(confDir string) error {
	err := os.Remove(filepath.Join(confDir, confListFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove cni config: %w", err)
	}
	return nil
}
