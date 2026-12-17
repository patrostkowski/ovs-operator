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
