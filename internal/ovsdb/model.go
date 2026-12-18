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
