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
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/go-logr/logr"
	"github.com/ovn-kubernetes/libovsdb/client"
	"github.com/ovn-kubernetes/libovsdb/ovsdb"
)

const (
	unixScheme        = "unix:"
	requestTimeout    = 5 * time.Second
	reconnectInterval = time.Second
)

var errNotConnected = errors.New("not connected to ovsdb")

// Client talks to the local OVSDB server and reconnects when it restarts.
type Client struct {
	cli     client.Client
	changes chan struct{}

	mu        sync.Mutex
	monitored bool
}

// NewClient returns a client for the OVSDB socket, without connecting.
func NewClient(socket string, log logr.Logger) (*Client, error) {
	dbModel, err := databaseModel()
	if err != nil {
		return nil, fmt.Errorf("build database model: %w", err)
	}

	cli, err := client.NewOVSDBClient(dbModel,
		client.WithEndpoint(unixScheme+socket),
		client.WithReconnect(requestTimeout, backoff.NewConstantBackOff(reconnectInterval)),
		client.WithLogger(&log),
	)
	if err != nil {
		return nil, fmt.Errorf("create ovsdb client: %w", err)
	}
	return &Client{cli: cli, changes: make(chan struct{}, 1)}, nil
}

// Close disconnects from OVSDB.
func (c *Client) Close() {
	c.cli.Close()
}

// ensureMonitored connects and fills the cache once, later reconnects are automatic.
func (c *Client) ensureMonitored(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.monitored {
		return c.requireConnected()
	}
	if err := c.cli.Connect(ctx); err != nil {
		return fmt.Errorf("connect to ovsdb: %w", err)
	}

	// Without explicit columns, libovsdb drops updates that contain a column missing from the model.
	var (
		root openVSwitch
		br   bridge
		p    port
		i    iface
	)
	monitor := c.cli.NewMonitor(
		client.WithTable(&root, &root.Bridges),
		client.WithTable(&br, &br.Name, &br.Ports, &br.OtherConfig),
		client.WithTable(&p, &p.Name, &p.Interfaces, &p.Protected, &p.ExternalIDs),
		client.WithTable(&i, &i.Name, &i.Type, &i.Options, &i.MTURequest, &i.OFPort, &i.Error),
	)
	if _, err := c.cli.Monitor(ctx, monitor); err != nil {
		return fmt.Errorf("monitor ovsdb: %w", err)
	}
	c.cli.Cache().AddEventHandler(c.changeHandler())
	c.monitored = true
	return nil
}

func (c *Client) requireConnected() error {
	if !c.cli.Connected() {
		return errNotConnected
	}
	return nil
}

// transact also checks each operation, because a rejected one is not an RPC error.
func (c *Client) transact(ctx context.Context, ops []ovsdb.Operation) error {
	results, err := c.cli.Transact(ctx, ops...)
	if err != nil {
		return fmt.Errorf("ovsdb transaction: %w", err)
	}
	opErrs, err := ovsdb.CheckOperationResults(results, ops)
	if err != nil {
		return fmt.Errorf("ovsdb transaction rejected: %w %v", err, opErrs)
	}
	return nil
}

// snapshot is a copy of the cached rows.
type snapshot struct {
	root    openVSwitch
	bridges map[string]*bridge
	ports   map[string]*port
	ifaces  map[string]*iface
}

func (c *Client) snapshot(ctx context.Context) (*snapshot, error) {
	var (
		roots   []openVSwitch
		bridges []bridge
		ports   []port
		ifaces  []iface
	)
	for _, rows := range []any{&roots, &bridges, &ports, &ifaces} {
		if err := c.cli.List(ctx, rows); err != nil {
			return nil, fmt.Errorf("list ovsdb rows: %w", err)
		}
	}
	if len(roots) != 1 {
		return nil, fmt.Errorf("expected 1 %s row, found %d", tableOpenVSwitch, len(roots))
	}

	s := &snapshot{
		root:    roots[0],
		bridges: make(map[string]*bridge, len(bridges)),
		ports:   make(map[string]*port, len(ports)),
		ifaces:  make(map[string]*iface, len(ifaces)),
	}
	for i := range bridges {
		s.bridges[bridges[i].Name] = &bridges[i]
	}
	for i := range ports {
		s.ports[ports[i].UUID] = &ports[i]
	}
	for i := range ifaces {
		s.ifaces[ifaces[i].UUID] = &ifaces[i]
	}
	return s, nil
}

// bridgePorts returns the ports of br by name.
func (s *snapshot) bridgePorts(br *bridge) map[string]*port {
	ports := make(map[string]*port, len(br.Ports))
	for _, uuid := range br.Ports {
		if p, ok := s.ports[uuid]; ok {
			ports[p.Name] = p
		}
	}
	return ports
}

// portInterface returns the single interface of p.
func (s *snapshot) portInterface(p *port) (*iface, error) {
	if len(p.Interfaces) != 1 {
		return nil, fmt.Errorf("port %s has %d interfaces, expected 1", p.Name, len(p.Interfaces))
	}
	i, ok := s.ifaces[p.Interfaces[0]]
	if !ok {
		return nil, fmt.Errorf("interface of port %s not found", p.Name)
	}
	return i, nil
}
