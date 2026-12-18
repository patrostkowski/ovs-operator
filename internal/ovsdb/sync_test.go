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
	_ "embed"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/ovn-kubernetes/libovsdb/database/inmemory"
	"github.com/ovn-kubernetes/libovsdb/model"
	"github.com/ovn-kubernetes/libovsdb/ovsdb"
	"github.com/ovn-kubernetes/libovsdb/server"
)

//go:embed testdata/schema.json
var schemaJSON []byte

const testWait = 5 * time.Second

// serverIface has a column that the client model lacks, like the real schema.
type serverIface struct {
	UUID       string            `ovsdb:"_uuid"`
	Name       string            `ovsdb:"name"`
	Type       string            `ovsdb:"type"`
	Options    map[string]string `ovsdb:"options"`
	MTURequest *int              `ovsdb:"mtu_request"`
	OFPort     *int              `ovsdb:"ofport"`
	Error      *string           `ovsdb:"error"`
	Statistics map[string]int    `ovsdb:"statistics"`
}

func newTestClient(t *testing.T) *Client {
	t.Helper()
	log := logr.Discard()

	serverModel, err := model.NewClientDBModel(databaseName, map[string]model.Model{
		tableOpenVSwitch: &openVSwitch{},
		tableBridge:      &bridge{},
		tablePort:        &port{},
		tableInterface:   &serverIface{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var schema ovsdb.DatabaseSchema
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		t.Fatal(err)
	}
	dbModel, errs := model.NewDatabaseModel(schema, serverModel)
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	db := inmemory.NewDatabase(map[string]model.ClientDBModel{databaseName: serverModel}, &log)
	srv, err := server.NewOvsdbServer(db, &log, dbModel)
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(t.TempDir(), "db.sock")
	go func() { _ = srv.Serve("unix", socket) }()
	t.Cleanup(srv.Close)
	eventually(t, "server ready", srv.Ready)

	c, err := NewClient(socket, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	eventually(t, "connect", func() bool { return c.ensureMonitored(t.Context()) == nil })

	ops, err := c.cli.Create(&openVSwitch{UUID: "root"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.transact(t.Context(), ops); err != nil {
		t.Fatal(err)
	}
	eventually(t, "root row", func() bool { _, err := c.snapshot(t.Context()); return err == nil })
	return c
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(testWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// settle syncs until nothing changes and returns the bridge ports by name.
func settle(t *testing.T, c *Client, desired State) (*snapshot, map[string]*port) {
	t.Helper()
	if _, err := c.Sync(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	eventually(t, "sync to settle", func() bool {
		changed, err := c.Sync(t.Context(), desired)
		return err == nil && !changed
	})
	s, err := c.snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s, s.bridgePorts(s.bridges[desired.Bridge])
}

func portNames(ports map[string]*port) []string {
	return slices.Sorted(maps.Keys(ports))
}

// ovs-vswitchd sets ofport together with columns that are not in our model.
func TestCheckSeesPortsComeUp(t *testing.T) {
	c := newTestClient(t)
	desired := State{Bridge: "br-ovs", MTU: 1450}
	settle(t, c, desired)

	up := ovsdb.Operation{
		Op:    ovsdb.OperationUpdate,
		Table: tableInterface,
		Where: []ovsdb.Condition{{Column: "name", Function: ovsdb.ConditionEqual, Value: desired.Bridge}},
		Row: ovsdb.Row{
			"ofport":     1,
			"statistics": ovsdb.OvsMap{GoMap: map[any]any{"rx_bytes": 1}},
		},
	}
	if err := c.transact(t.Context(), []ovsdb.Operation{up}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "check to pass", func() bool { return c.Check(t.Context(), desired) == nil })
}

func TestSync(t *testing.T) {
	c := newTestClient(t)
	tun := func(node, ip string) Tunnel {
		return Tunnel{Name: "tun-" + node, Node: node, Type: "geneve", RemoteIP: ip, Key: 100, Port: 6081}
	}
	desired := State{Bridge: "br-ovs", HWAddr: "02:00:00:00:00:01", MTU: 1450, Tunnels: []Tunnel{tun("b", "10.0.0.2"), tun("c", "10.0.0.3")}}

	s, ports := settle(t, c, desired)
	if got, want := portNames(ports), []string{"br-ovs", "tun-b", "tun-c"}; !slices.Equal(got, want) {
		t.Fatalf("ports after create = %v, want %v", got, want)
	}
	if !ports["tun-b"].Protected {
		t.Error("tunnel port must be protected")
	}
	if ports["br-ovs"].Protected {
		t.Error("local port must not be protected")
	}
	if len(s.root.Bridges) != 1 {
		t.Errorf("root has %d bridges, want 1", len(s.root.Bridges))
	}

	// Drain signals caused by our own changes.
	time.Sleep(100 * time.Millisecond)
	select {
	case <-c.Changes():
	default:
	}
	unprotect := ovsdb.Operation{
		Op:    ovsdb.OperationUpdate,
		Table: tablePort,
		Where: []ovsdb.Condition{{Column: "name", Function: ovsdb.ConditionEqual, Value: "tun-b"}},
		Row:   ovsdb.Row{"protected": false},
	}
	if err := c.transact(t.Context(), []ovsdb.Operation{unprotect}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Changes():
	case <-time.After(testWait):
		t.Error("changing a tunnel must send a signal")
	}
	eventually(t, "protected to be restored", func() bool {
		changed, err := c.Sync(t.Context(), desired)
		return err == nil && changed
	})
	s, ports = settle(t, c, desired)
	if !ports["tun-b"].Protected {
		t.Error("protected must be restored")
	}

	// A port we do not own must survive every sync.
	ops, uuid, err := c.createPort(&port{Name: "pod"}, &iface{})
	if err != nil {
		t.Fatal(err)
	}
	br := s.bridges[desired.Bridge]
	attach, err := c.cli.Where(br).Mutate(br, model.Mutation{
		Field: &br.Ports, Mutator: ovsdb.MutateOperationInsert, Value: []string{uuid},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.transact(t.Context(), append(ops, attach...)); err != nil {
		t.Fatal(err)
	}

	desired.MTU = 1400
	desired.HWAddr = "02:00:00:00:00:02"
	desired.Tunnels = []Tunnel{tun("b", "10.0.0.22"), tun("d", "10.0.0.4")}
	s, ports = settle(t, c, desired)
	if got, want := portNames(ports), []string{"br-ovs", "pod", "tun-b", "tun-d"}; !slices.Equal(got, want) {
		t.Fatalf("ports after update = %v, want %v", got, want)
	}
	if got := s.bridges[desired.Bridge].OtherConfig[otherConfigHWAddr]; got != desired.HWAddr {
		t.Errorf("hwaddr = %q, want %q", got, desired.HWAddr)
	}
	tunB, err := s.portInterface(ports["tun-b"])
	if err != nil {
		t.Fatal(err)
	}
	if got := tunB.Options[optionRemoteIP]; got != "10.0.0.22" {
		t.Errorf("remote_ip = %q after the node address changed", got)
	}
	local, err := s.portInterface(ports["br-ovs"])
	if err != nil {
		t.Fatal(err)
	}
	if local.MTURequest == nil || *local.MTURequest != 1400 {
		t.Errorf("mtu_request = %v, want 1400", local.MTURequest)
	}

	if err := c.DeleteBridge(t.Context(), desired.Bridge); err != nil {
		t.Fatal(err)
	}
	eventually(t, "bridge to be deleted", func() bool {
		s, err := c.snapshot(t.Context())
		return err == nil && len(s.bridges) == 0 && len(s.root.Bridges) == 0
	})
	settle(t, c, desired)

	// No ovs-vswitchd runs here, so no port ever gets an ofport.
	if err := c.Check(t.Context(), desired); err == nil {
		t.Error("check must fail while ports are not up")
	}
}
