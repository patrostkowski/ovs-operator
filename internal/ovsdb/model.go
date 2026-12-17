// Package ovsdb applies bridge and tunnel configuration to the local Open vSwitch.
package ovsdb

import "github.com/ovn-kubernetes/libovsdb/model"

const (
	databaseName = "Open_vSwitch"

	tableOpenVSwitch = "Open_vSwitch"
	tableBridge      = "Bridge"
	tablePort        = "Port"
	tableInterface   = "Interface"
)

type openVSwitch struct {
	UUID    string   `ovsdb:"_uuid"`
	Bridges []string `ovsdb:"bridges"`
}

type bridge struct {
	UUID  string   `ovsdb:"_uuid"`
	Name  string   `ovsdb:"name"`
	Ports []string `ovsdb:"ports"`

	OtherConfig map[string]string `ovsdb:"other_config"`
}

type port struct {
	UUID        string            `ovsdb:"_uuid"`
	Name        string            `ovsdb:"name"`
	Interfaces  []string          `ovsdb:"interfaces"`
	Protected   bool              `ovsdb:"protected"`
	ExternalIDs map[string]string `ovsdb:"external_ids"`
}

type iface struct {
	UUID       string            `ovsdb:"_uuid"`
	Name       string            `ovsdb:"name"`
	Type       string            `ovsdb:"type"`
	Options    map[string]string `ovsdb:"options"`
	MTURequest *int              `ovsdb:"mtu_request"`
	OFPort     *int              `ovsdb:"ofport"`
	Error      *string           `ovsdb:"error"`
}

func databaseModel() (model.ClientDBModel, error) {
	return model.NewClientDBModel(databaseName, map[string]model.Model{
		tableOpenVSwitch: &openVSwitch{},
		tableBridge:      &bridge{},
		tablePort:        &port{},
		tableInterface:   &iface{},
	})
}
