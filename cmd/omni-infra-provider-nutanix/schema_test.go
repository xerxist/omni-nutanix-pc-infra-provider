// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider"
)

// TestSchemaValidation checks the MachineClass form schema the way Omni does,
// including fields the Omni form sends as "" once they are cleared, and that
// the provider accepts what the form accepts.
func TestSchemaValidation(t *testing.T) {
	t.Parallel()

	compiled, err := compileProviderSchema(schema)
	if err != nil {
		t.Fatal(err)
	}

	const common = "cpu: 2\ncores: 1\nmemory_mb: 4096\ndisk_gb: 20\n"

	for _, tc := range []struct {
		name string
		data string
		ok   bool
	}{
		{"names", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", true},
		{"UUIDs", common + "cluster_uuid: 0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\ncontainer_uuid: 1b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\n" +
			"subnet_uuid: 2b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\nimage_uuid: 3b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\n", true},
		{"fields cleared in the form", common + "cluster_name: c1\ncluster_uuid: \"\"\ncontainer_name: ct1\ncontainer_uuid: \"\"\n" +
			"subnet_name: s1\nsubnet_uuid: \"\"\nvpc_name: \"\"\nvpc_uuid: \"\"\nimage_name: talos\nimage_uuid: \"\"\n" +
			"additional_nics: [{subnet_name: s2, subnet_uuid: \"\", vpc_name: \"\", vpc_uuid: \"\"}]\n", true},
		{"image import", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_import: true\n" +
			"initial_extensions: [siderolabs/qemu-guest-agent]\n", true},
		{"cluster only as an empty name", common + "cluster_name: \"\"\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", false},
		{"no subnet", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_uuid: \"\"\nimage_name: talos\n", false},
		{"no container", common + "cluster_name: c1\ncontainer_name: \"\"\nsubnet_name: s1\nimage_name: talos\n", false},
		{"bad cluster UUID", common + "cluster_uuid: not-a-uuid\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", false},
		{"UUID in uppercase", common + "cluster_uuid: 0B6F4D1E-8A8E-4D37-9D4E-1C2F0E7F9A01\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", true},
		{"UUID in braces", common + "cluster_uuid: \"{0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01}\"\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", false},
		{"UUID without dashes", common + "cluster_uuid: 0b6f4d1e8a8e4d379d4e1c2f0e7f9a01\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n", false},
		{"category by UUID", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"categories: [{uuid: 4b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01}]\n", true},
		{"category by key and value, UUID cleared", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"categories: [{uuid: \"\", key: Environment, value: Production}]\n", true},
		{"category with a bad UUID", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"categories: [{uuid: \"urn:uuid:4b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01\"}]\n", false},
		{"DNS and time servers", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"nameservers: [10.0.10.2, \"2001:db8::53\"]\nsearch_domains: [example.com]\ntime_servers: [ntp.example.com, 10.0.10.3]\n", true},
		{"DNS server by name", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"nameservers: [dns.example.com]\n", false},
		{"time server with a slash", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"time_servers: [ntp.example.com/x]\n", false},
		{"empty time server", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"time_servers: [\"\"]\n", false},
		{"additional NIC without subnet", common + "cluster_name: c1\ncontainer_name: ct1\nsubnet_name: s1\nimage_name: talos\n" +
			"additional_nics: [{subnet_name: \"\", vpc_name: v1}]\n", false},
	} {
		var v any
		if err := yaml.Unmarshal([]byte(tc.data), &v); err != nil {
			t.Fatal(err)
		}

		err := compiled.Validate(v)
		if (err == nil) != tc.ok {
			t.Errorf("%s: schema Validate() = %v, want ok=%v", tc.name, err, tc.ok)
		}

		if !tc.ok {
			continue
		}

		// What the form accepts, the provider must accept too.
		var data provider.Data
		if err := yaml.Unmarshal([]byte(tc.data), &data); err != nil {
			t.Errorf("%s: provider cannot read the data: %v", tc.name, err)

			continue
		}

		if err := data.Validate(); err != nil {
			t.Errorf("%s: provider rejects data the form accepts: %v", tc.name, err)
		}
	}
}

// TestSchemaFieldsAreGrouped checks that every field carries a group title, as
// the Omni form has no sections and shows the title as the field label.
func TestSchemaFieldsAreGrouped(t *testing.T) {
	t.Parallel()

	var root struct {
		Properties json.RawMessage `json:"properties"`
	}

	if err := json.Unmarshal([]byte(schema), &root); err != nil {
		t.Fatal(err)
	}

	var titles map[string]struct {
		Title string `json:"title"`
	}

	if err := json.Unmarshal(root.Properties, &titles); err != nil {
		t.Fatal(err)
	}

	dec := json.NewDecoder(bytes.NewReader(root.Properties))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}

	groups := []string{"Placement", "Image", "Hardware", "Network", "Prism"}
	last := -1

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}

		key, _ := tok.(string)

		var skip json.RawMessage
		if err = dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}

		group, label, ok := strings.Cut(titles[key].Title, ": ")
		at := slices.Index(groups, group)

		switch {
		case !ok || at < 0 || label == "":
			t.Errorf("%s: title %q is not \"<group>: <label>\" with a group out of %q", key, titles[key].Title, groups)
		case at < last:
			t.Errorf("%s: group %q comes after a later group; keep the fields of a group together", key, group)
		default:
			last = at
		}
	}
}

// TestNameserverPattern checks that every DNS server the form accepts is one
// the provider accepts too, so a machine class Omni saves never fails every
// machine later, and that ordinary addresses pass both.
func TestNameserverPattern(t *testing.T) {
	t.Parallel()

	compiled, err := compileProviderSchema(schema)
	if err != nil {
		t.Fatal(err)
	}

	accept := func(server string) (bool, bool) {
		data := "cpu: 2\ncores: 1\nmemory_mb: 4096\ndisk_gb: 20\ncluster_name: c1\ncontainer_name: ct1\n" +
			"subnet_name: s1\nimage_name: talos\nnameservers: [\"" + server + "\"]\n"

		var v any
		if err := yaml.Unmarshal([]byte(data), &v); err != nil {
			t.Fatal(err)
		}

		var d provider.Data
		if err := yaml.Unmarshal([]byte(data), &d); err != nil {
			t.Fatal(err)
		}

		return compiled.Validate(v) == nil, d.Validate() == nil
	}

	for _, server := range []string{"10.0.10.2", "1.1.1.1", "255.255.255.255", "2001:db8::53", "2001:DB8:0:0:0:0:0:1", "fe80::1", "::1"} {
		if form, prov := accept(server); !form || !prov {
			t.Errorf("%q: form %v, provider %v; want both to accept", server, form, prov)
		}
	}

	for _, server := range []string{
		"", " 10.0.0.1", "10.0.10", "...", "1.2.3.256", "010.0.0.1", "1.2.3.4.5",
		"::", "0.0.0.0", "0:0:0:0:0:0:0:0", "224.0.0.1", "239.255.255.250", "ff02::1", "FF05::2",
		"1:2:3:4:5:6:7:8:9", "1::2::3", "fe80::1%eth0", "::ffff:10.0.0.1", "dns.example.com", "12345::",
	} {
		if form, prov := accept(server); form && !prov {
			t.Errorf("%q: the form accepts it but the provider does not", server)
		}
	}
}
