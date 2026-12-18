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

package ovsdb

import (
	"context"
	"fmt"

	"github.com/ovn-kubernetes/libovsdb/cache"
	"github.com/ovn-kubernetes/libovsdb/model"
	"github.com/ovn-kubernetes/libovsdb/ovsdb"
)

// Changes signals that someone changed or removed a bridge or one of our tunnels.
func (c *Client) Changes() <-chan struct{} {
	return c.changes
}

func (c *Client) notify() {
	select {
	case c.changes <- struct{}{}:
	default:
	}
}

func (c *Client) changeHandler() cache.EventHandler {
	return &cache.EventHandlerFuncs{
		UpdateFunc: func(_ string, before, _ model.Model) {
			if isTunnel(before) {
				c.notify()
			}
		},
		DeleteFunc: func(_ string, deleted model.Model) {
			if _, ok := deleted.(*bridge); ok || isTunnel(deleted) {
				c.notify()
			}
		},
	}
}

func isTunnel(m model.Model) bool {
	p, ok := m.(*port)
	if !ok {
		return false
	}
	_, owned := p.ExternalIDs[externalIDNode]
	return owned
}

// DeleteBridge removes the bridge with all its ports.
func (c *Client) DeleteBridge(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	if err := c.ensureMonitored(ctx); err != nil {
		return err
	}
	current, err := c.snapshot(ctx)
	if err != nil {
		return err
	}
	br, ok := current.bridges[name]
	if !ok {
		return nil
	}
	if err := c.transact(ctx, []ovsdb.Operation{
		mutateBridges(ovsdb.MutateOperationDelete, current.root.UUID, br.UUID),
	}); err != nil {
		return fmt.Errorf("delete bridge %s: %w", name, err)
	}
	return nil
}
