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
