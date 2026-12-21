// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

// Package formschema fills the machine class JSON schema with the names Prism
// Central has, so the Omni machine class form shows them as dropdowns.
//
// Omni also validates provider data against this schema whenever a machine
// class changes, so every name the provider accepts must be in the lists. A
// list is only added when it was read completely and has values, as an enum
// that misses a name would reject a valid machine class. The UUID fields stay
// free text.
package formschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
)

// Build returns base with enum lists taken from the inventory. The order of
// the schema's keys is kept, as the Omni form shows fields in that order.
func Build(base string, inv *client.Inventory) (string, error) {
	if inv == nil {
		return base, nil
	}

	var root object

	if err := json.Unmarshal([]byte(base), &root); err != nil {
		return "", fmt.Errorf("failed to parse the schema: %w", err)
	}

	for _, field := range fields(inv) {
		if len(field.values) == 0 {
			continue
		}

		values := field.values
		if field.optional {
			// A name field may be left empty when its UUID field is used, and
			// a field cleared in the form is stored as an empty string.
			values = append([]string{""}, values...)
		}

		if err := root.setEnum(field.path, values); err != nil {
			return "", fmt.Errorf("schema field %v: %w", field.path, err)
		}
	}

	out, err := json.Marshal(root)
	if err != nil {
		return "", err
	}

	var indented bytes.Buffer

	if err = json.Indent(&indented, out, "", "  "); err != nil {
		return "", err
	}

	return indented.String() + "\n", nil
}

type field struct {
	path     []string
	values   []string
	optional bool
}

// fields lists the schema properties to fill and their values.
func fields(inv *client.Inventory) []field {
	return []field{
		{[]string{"cluster_name"}, inv.Clusters, true},
		{[]string{"container_name"}, inv.Containers, true},
		{[]string{"image_name"}, inv.Images, true},
		{[]string{"subnet_name"}, inv.Subnets, true},
		{[]string{"vpc_name"}, inv.VPCs, true},
		{[]string{"additional_nics", "items", "subnet_name"}, inv.Subnets, true},
		{[]string{"additional_nics", "items", "vpc_name"}, inv.VPCs, true},
		{[]string{"categories", "items", "key"}, inv.CategoryKeys, false},
		{[]string{"categories", "items", "value"}, inv.CategoryValues, false},
	}
}

// member is one key of a JSON object, in document order.
type member struct {
	key   string
	value json.RawMessage
}

// object is a JSON object that keeps the order of its keys.
type object []member

func (o *object) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))

	tok, err := dec.Token()
	if err != nil {
		return err
	}

	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return errors.New("not a JSON object")
	}

	*o = nil

	for dec.More() {
		tok, err = dec.Token()
		if err != nil {
			return err
		}

		key, ok := tok.(string)
		if !ok {
			return errors.New("object key is not a string")
		}

		var value json.RawMessage

		if err = dec.Decode(&value); err != nil {
			return err
		}

		*o = append(*o, member{key: key, value: value})
	}

	_, err = dec.Token()

	return err
}

func (o object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			buf.WriteByte(',')
		}

		key, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}

		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(m.value)
	}

	buf.WriteByte('}')

	return buf.Bytes(), nil
}

func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == key {
			return m.value, true
		}
	}

	return nil, false
}

// set replaces the value of key, or adds key at the end.
func (o *object) set(key string, value json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = value

			return
		}
	}

	*o = append(*o, member{key: key, value: value})
}

// setEnum sets the enum of the property at fieldPath. Each element is a
// property name, except "items", which steps into an array's item schema.
func (o *object) setEnum(fieldPath []string, values []string) error {
	return o.update(fieldPath, func(schema *object) error {
		list := slices.Clone(values)
		slices.Sort(list)

		raw, err := json.Marshal(slices.Compact(list))
		if err != nil {
			return err
		}

		schema.set("enum", raw)

		return nil
	})
}

// update applies change to the schema at fieldPath, below o.
func (o *object) update(fieldPath []string, change func(*object) error) error {
	if len(fieldPath) == 0 {
		return change(o)
	}

	container, key := "properties", fieldPath[0]
	if key == "items" {
		container = ""
	}

	var holder object

	if container == "" {
		holder = *o
	} else {
		raw, ok := o.get(container)
		if !ok {
			return fmt.Errorf("no %q", container)
		}

		if err := json.Unmarshal(raw, &holder); err != nil {
			return err
		}
	}

	raw, ok := holder.get(key)
	if !ok {
		return fmt.Errorf("no property %q", key)
	}

	var child object

	if err := json.Unmarshal(raw, &child); err != nil {
		return err
	}

	if err := child.update(fieldPath[1:], change); err != nil {
		return err
	}

	childRaw, err := json.Marshal(child)
	if err != nil {
		return err
	}

	holder.set(key, childRaw)

	if container == "" {
		*o = holder

		return nil
	}

	holderRaw, err := json.Marshal(holder)
	if err != nil {
		return err
	}

	o.set(container, holderRaw)

	return nil
}
