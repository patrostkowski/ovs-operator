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

package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	cleanupTimeout     = 15 * time.Second
	bridgePollInterval = 200 * time.Millisecond

	markerMode fs.FileMode = 0o644
)

// Cleaner removes everything from a node that was unlabeled.
type Cleaner struct {
	// APIReader reads the node, because the cache has stopped by then.
	APIReader client.Reader
	NodeName  string
	Bridge    string
	OVS       interface {
		DeleteBridge(ctx context.Context, name string) error
	}
	// Primary is nil in secondary mode.
	Primary interface{ Cleanup() error }
	// Marker is a file that keeps the ovs container running until the agent is done.
	Marker string
}

// HoldOVS creates the marker as soon as ctx is done, and returns a function that removes it.
func (c *Cleaner) HoldOVS(ctx context.Context) (release func()) {
	remove := func() {
		if err := os.Remove(c.Marker); err != nil && !errors.Is(err, fs.ErrNotExist) {
			ctrl.Log.Error(err, "remove marker")
		}
	}
	remove()
	context.AfterFunc(ctx, func() {
		if err := os.WriteFile(c.Marker, nil, markerMode); err != nil {
			ctrl.Log.Error(err, "create marker")
		}
	})
	return remove
}

// Run does nothing on a normal restart, when the node is still labeled.
func (c *Cleaner) Run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()

	var node corev1.Node
	// APIReader: the cache is already stopped.
	if err := c.APIReader.Get(ctx, client.ObjectKey{Name: c.NodeName}, &node); err != nil {
		return fmt.Errorf("get node: %w", err)
	}
	if node.Labels[meta.LabelEnabled] == meta.LabelEnabledValue {
		return nil
	}

	ctrl.Log.Info("node is no longer labeled, removing the network")
	if c.Primary != nil {
		if err := c.Primary.Cleanup(); err != nil {
			return err
		}
	}
	if err := c.OVS.DeleteBridge(ctx, c.Bridge); err != nil {
		return err
	}
	err := wait.PollUntilContextCancel(ctx, bridgePollInterval, true, func(context.Context) (bool, error) {
		_, err := net.InterfaceByName(c.Bridge)
		return err != nil, nil
	})
	if err != nil {
		return fmt.Errorf("wait for %s to disappear: %w", c.Bridge, err)
	}
	return nil
}
