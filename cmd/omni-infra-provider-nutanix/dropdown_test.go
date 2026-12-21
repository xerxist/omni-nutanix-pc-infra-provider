// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/formschema"
	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
)

// TestDropdownSchema checks the schema with Prism Central names as Omni sees
// it: names in the lists pass, other names fail, and UUID fields stay free.
func TestDropdownSchema(t *testing.T) {
	t.Parallel()

	inv := &client.Inventory{
		Clusters:       []string{"cluster-a", "cluster-b"},
		Containers:     []string{"default", "fast"},
		Subnets:        []string{"vlan10", "vlan20"},
		VPCs:           []string{"vpc1"},
		Images:         []string{"talos-1.12"},
		CategoryKeys:   []string{"AppType", "Environment"},
		CategoryValues: []string{"Kubernetes", "Production"},
	}

	built, err := formschema.Build(schema, inv)
	if err != nil {
		t.Fatal(err)
	}

	compiled, err := compileProviderSchema(built)
	if err != nil {
		t.Fatalf("Omni cannot compile the schema: %v", err)
	}

	const common = "cpu: 2\ncores: 1\nmemory_mb: 4096\ndisk_gb: 20\n"

	for _, tc := range []struct {
		name, data string
		ok         bool
	}{
		{"names from the lists", common + "cluster_name: cluster-a\ncontainer_name: fast\nsubnet_name: vlan20\nimage_name: talos-1.12\n" +
			"additional_nics: [{subnet_name: vlan10, vpc_name: vpc1}]\ncategories: [{key: AppType, value: Kubernetes}]\n", true},
		{"UUIDs, names left empty", common + "cluster_name: \"\"\ncluster_uuid: 0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\n" +
			"container_uuid: 1b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\nsubnet_uuid: 2b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\n" +
			"image_uuid: 3b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\n", true},
		{"unknown cluster", common + "cluster_name: cluster-z\ncontainer_name: fast\nsubnet_name: vlan20\nimage_name: talos-1.12\n", false},
		{"unknown additional subnet", common + "cluster_name: cluster-a\ncontainer_name: fast\nsubnet_name: vlan20\nimage_name: talos-1.12\n" +
			"additional_nics: [{subnet_name: vlan99}]\n", false},
		{"unknown category key", common + "cluster_name: cluster-a\ncontainer_name: fast\nsubnet_name: vlan20\nimage_name: talos-1.12\n" +
			"categories: [{key: Owner, value: Kubernetes}]\n", false},
	} {
		var v any
		if err := yaml.Unmarshal([]byte(tc.data), &v); err != nil {
			t.Fatal(err)
		}

		if err := compiled.Validate(v); (err == nil) != tc.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}

	// The form shows fields in schema order, so the lists must not move them.
	if got, want := propertyOrder(t, built), propertyOrder(t, schema); !slices.Equal(got, want) {
		t.Errorf("field order changed:\n got %v\nwant %v", got, want)
	}
}

// TestDropdownSchemaPartial checks that a list Prism Central did not return
// leaves that field free text.
func TestDropdownSchemaPartial(t *testing.T) {
	t.Parallel()

	built, err := formschema.Build(schema, &client.Inventory{Subnets: []string{"vlan10"}})
	if err != nil {
		t.Fatal(err)
	}

	compiled, err := compileProviderSchema(built)
	if err != nil {
		t.Fatal(err)
	}

	var v any
	if err := yaml.Unmarshal([]byte("cpu: 2\ncores: 1\nmemory_mb: 4096\ndisk_gb: 20\ncluster_name: any-cluster\n"+
		"container_name: any\nsubnet_name: vlan10\nimage_name: any\n"), &v); err != nil {
		t.Fatal(err)
	}

	if err := compiled.Validate(v); err != nil {
		t.Errorf("fields without a list must stay free text: %v", err)
	}
}

func propertyOrder(t *testing.T, schema string) []string {
	t.Helper()

	var root struct {
		Properties json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(schema), &root); err != nil {
		t.Fatal(err)
	}

	dec := json.NewDecoder(bytes.NewReader(root.Properties))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}

	var keys []string

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}

		keys = append(keys, tok.(string))

		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}

	return keys
}
