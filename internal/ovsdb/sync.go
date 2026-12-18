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
	"maps"
	"regexp"
	"strconv"

	"github.com/ovn-kubernetes/libovsdb/model"
	"github.com/ovn-kubernetes/libovsdb/ovsdb"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	// externalIDNode marks a port as ours and names the node it leads to.
	externalIDNode = meta.Domain + "/node"

	interfaceInternal = "internal"

	// otherConfigHWAddr fixes the MAC, which OVS otherwise derives from the ports.
	otherConfigHWAddr = "hwaddr"

	optionRemoteIP = "remote_ip"
	optionKey      = "key"
	optionDstPort  = "dst_port"

	uuidPrefixBridge    = "bridge_"
	uuidPrefixPort      = "port_"
	uuidPrefixInterface = "iface_"

	columnUUID    = "_uuid"
	columnBridges = "bridges"
)

// invalidUUIDChars are not allowed in an OVSDB named-uuid.
var invalidUUIDChars = regexp.MustCompile(`[^A-Za-z0-9_]`)

// State is the desired bridge with its tunnels.
type State struct {
	Bridge  string
	HWAddr  string
	MTU     int
	Tunnels []Tunnel
}

// Tunnel is a point to point tunnel to another node.
type Tunnel struct {
	Name     string
	Node     string
	Type     string
	RemoteIP string
	Key      int
	Port     int
}

func (t Tunnel) options() map[string]string {
	return map[string]string{
		optionRemoteIP: t.RemoteIP,
		optionKey:      strconv.Itoa(t.Key),
		optionDstPort:  strconv.Itoa(t.Port),
	}
}

func (t Tunnel) externalIDs() map[string]string {
	return map[string]string{externalIDNode: t.Node}
}

// Sync applies desired in one transaction and reports whether anything changed.
func (c *Client) Sync(ctx context.Context, desired State) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	if err := c.ensureMonitored(ctx); err != nil {
		return false, err
	}
	current, err := c.snapshot(ctx)
	if err != nil {
		return false, err
	}

	ops, err := c.plan(current, desired)
	if err != nil || len(ops) == 0 {
		return false, err
	}
	return true, c.transact(ctx, ops)
}

// Check fails unless ovs-vswitchd has brought up the bridge and every tunnel.
func (c *Client) Check(ctx context.Context, desired State) error {
	if err := c.requireConnected(); err != nil {
		return err
	}
	current, err := c.snapshot(ctx)
	if err != nil {
		return err
	}
	br, ok := current.bridges[desired.Bridge]
	if !ok {
		return fmt.Errorf("bridge %s does not exist", desired.Bridge)
	}

	ports := current.bridgePorts(br)
	errs := []error{checkPort(current, ports, desired.Bridge)}
	for _, t := range desired.Tunnels {
		errs = append(errs, checkPort(current, ports, t.Name))
	}
	return errors.Join(errs...)
}

func checkPort(current *snapshot, ports map[string]*port, name string) error {
	p, ok := ports[name]
	if !ok {
		return fmt.Errorf("port %s does not exist", name)
	}
	i, err := current.portInterface(p)
	if err != nil {
		return err
	}
	if i.Error != nil && *i.Error != "" {
		return fmt.Errorf("port %s: %s", name, *i.Error)
	}
	if i.OFPort == nil || *i.OFPort < 0 {
		return fmt.Errorf("port %s is not up yet", name)
	}
	return nil
}

func (c *Client) plan(current *snapshot, desired State) ([]ovsdb.Operation, error) {
	br, ok := current.bridges[desired.Bridge]
	if !ok {
		return c.createBridge(current, desired)
	}

	ports := current.bridgePorts(br)
	ops, err := c.updateMTU(current, ports, desired)
	if err != nil {
		return nil, err
	}

	hwaddrOps, err := c.updateHWAddr(br, desired.HWAddr)
	if err != nil {
		return nil, err
	}
	ops = append(ops, hwaddrOps...)

	var added, removed []string
	wanted := make(map[string]bool, len(desired.Tunnels))
	for _, t := range desired.Tunnels {
		wanted[t.Name] = true
		tunnelOps, uuid, err := c.ensureTunnel(current, ports[t.Name], t)
		if err != nil {
			return nil, err
		}
		ops = append(ops, tunnelOps...)
		if uuid != "" {
			added = append(added, uuid)
		}
	}
	for name, p := range ports {
		if _, owned := p.ExternalIDs[externalIDNode]; owned && !wanted[name] {
			removed = append(removed, p.UUID)
		}
	}

	// Removed ports have no other reference, so OVSDB garbage collects them.
	for _, m := range []struct {
		mutator ovsdb.Mutator
		uuids   []string
	}{
		{ovsdb.MutateOperationDelete, removed},
		{ovsdb.MutateOperationInsert, added},
	} {
		if len(m.uuids) == 0 {
			continue
		}
		mutateOps, err := c.cli.Where(br).Mutate(br, model.Mutation{Field: &br.Ports, Mutator: m.mutator, Value: m.uuids})
		if err != nil {
			return nil, fmt.Errorf("plan ports of bridge %s: %w", br.Name, err)
		}
		ops = append(ops, mutateOps...)
	}
	return ops, nil
}

func (c *Client) createBridge(current *snapshot, desired State) ([]ovsdb.Operation, error) {
	ops, local, err := c.createPort(
		&port{Name: desired.Bridge},
		&iface{Type: interfaceInternal, MTURequest: &desired.MTU},
	)
	if err != nil {
		return nil, err
	}

	ports := []string{local}
	for _, t := range desired.Tunnels {
		tunnelOps, uuid, err := c.createTunnel(t)
		if err != nil {
			return nil, err
		}
		ops = append(ops, tunnelOps...)
		ports = append(ports, uuid)
	}

	br := &bridge{
		UUID:        namedUUID(uuidPrefixBridge, desired.Bridge),
		Name:        desired.Bridge,
		Ports:       ports,
		OtherConfig: map[string]string{otherConfigHWAddr: desired.HWAddr},
	}
	bridgeOps, err := c.cli.Create(br)
	if err != nil {
		return nil, fmt.Errorf("plan bridge %s: %w", br.Name, err)
	}
	ops = append(ops, bridgeOps...)
	return append(ops, mutateBridges(ovsdb.MutateOperationInsert, current.root.UUID, br.UUID)), nil
}

func (c *Client) updateHWAddr(br *bridge, hwaddr string) ([]ovsdb.Operation, error) {
	if br.OtherConfig[otherConfigHWAddr] == hwaddr {
		return nil, nil
	}
	otherConfig := maps.Clone(br.OtherConfig)
	if otherConfig == nil {
		otherConfig = map[string]string{}
	}
	otherConfig[otherConfigHWAddr] = hwaddr
	br.OtherConfig = otherConfig
	ops, err := c.cli.Where(br).Update(br, &br.OtherConfig)
	if err != nil {
		return nil, fmt.Errorf("plan hwaddr of bridge %s: %w", br.Name, err)
	}
	return ops, nil
}

func (c *Client) updateMTU(current *snapshot, ports map[string]*port, desired State) ([]ovsdb.Operation, error) {
	local, ok := ports[desired.Bridge]
	if !ok {
		return nil, fmt.Errorf("bridge %s has no local port", desired.Bridge)
	}
	i, err := current.portInterface(local)
	if err != nil {
		return nil, err
	}
	if i.MTURequest != nil && *i.MTURequest == desired.MTU {
		return nil, nil
	}

	i.MTURequest = &desired.MTU
	ops, err := c.cli.Where(i).Update(i, &i.MTURequest)
	if err != nil {
		return nil, fmt.Errorf("plan mtu of bridge %s: %w", desired.Bridge, err)
	}
	return ops, nil
}

// ensureTunnel returns the UUID of the port only when it has to be created.
func (c *Client) ensureTunnel(current *snapshot, p *port, t Tunnel) ([]ovsdb.Operation, string, error) {
	if p == nil {
		return c.createTunnel(t)
	}
	i, err := current.portInterface(p)
	if err != nil {
		return nil, "", err
	}

	var ops []ovsdb.Operation
	if i.Type != t.Type || !maps.Equal(i.Options, t.options()) {
		i.Type, i.Options = t.Type, t.options()
		ifaceOps, err := c.cli.Where(i).Update(i, &i.Type, &i.Options)
		if err != nil {
			return nil, "", fmt.Errorf("plan interface %s: %w", t.Name, err)
		}
		ops = append(ops, ifaceOps...)
	}
	if !p.Protected || !maps.Equal(p.ExternalIDs, t.externalIDs()) {
		p.Protected, p.ExternalIDs = true, t.externalIDs()
		portOps, err := c.cli.Where(p).Update(p, &p.Protected, &p.ExternalIDs)
		if err != nil {
			return nil, "", fmt.Errorf("plan port %s: %w", t.Name, err)
		}
		ops = append(ops, portOps...)
	}
	return ops, "", nil
}

// createTunnel sets protected, because protected ports never forward to each other and the mesh would loop.
func (c *Client) createTunnel(t Tunnel) ([]ovsdb.Operation, string, error) {
	return c.createPort(
		&port{Name: t.Name, Protected: true, ExternalIDs: t.externalIDs()},
		&iface{Type: t.Type, Options: t.options()},
	)
}

// createPort creates p with i as its only interface and returns the port's named UUID.
func (c *Client) createPort(p *port, i *iface) ([]ovsdb.Operation, string, error) {
	i.Name = p.Name
	i.UUID = namedUUID(uuidPrefixInterface, p.Name)
	p.UUID = namedUUID(uuidPrefixPort, p.Name)
	p.Interfaces = []string{i.UUID}

	ifaceOps, err := c.cli.Create(i)
	if err != nil {
		return nil, "", fmt.Errorf("plan interface %s: %w", i.Name, err)
	}
	portOps, err := c.cli.Create(p)
	if err != nil {
		return nil, "", fmt.Errorf("plan port %s: %w", p.Name, err)
	}
	return append(ifaceOps, portOps...), p.UUID, nil
}

// mutateBridges is a raw operation because libovsdb cannot select the index-less root row.
func mutateBridges(mutator ovsdb.Mutator, rootUUID, bridgeUUID string) ovsdb.Operation {
	return ovsdb.Operation{
		Op:    ovsdb.OperationMutate,
		Table: tableOpenVSwitch,
		Where: []ovsdb.Condition{{
			Column:   columnUUID,
			Function: ovsdb.ConditionEqual,
			Value:    ovsdb.UUID{GoUUID: rootUUID},
		}},
		Mutations: []ovsdb.Mutation{{
			Column:  columnBridges,
			Mutator: mutator,
			Value:   ovsdb.OvsSet{GoSet: []any{ovsdb.UUID{GoUUID: bridgeUUID}}},
		}},
	}
}

func namedUUID(prefix, name string) string {
	return prefix + invalidUUIDChars.ReplaceAllString(name, "_")
}
