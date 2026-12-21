// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestInventory(t *testing.T) {
	t.Parallel()

	manyImages := make([]string, 0, maxInventoryNames+1)
	for i := range maxInventoryNames + 1 {
		manyImages = append(manyImages, fmt.Sprintf(`{"extId":"id-%d","name":"image-%d"}`, i, i))
	}

	responses := map[string]string{
		"/api/clustermgmt/v4.0/config/clusters": `[
			{"extId":"c1","name":"cluster-b","config":{"clusterFunction":["AOS"],"hypervisorTypes":["AHV"]}},
			{"extId":"c2","name":"pc","config":{"clusterFunction":["PRISM_CENTRAL"],"hypervisorTypes":["AHV"]}},
			{"extId":"c3","name":"esx","config":{"clusterFunction":["AOS"],"hypervisorTypes":["ESX"]}},
			{"extId":"c4","name":"cluster-a","config":{"clusterFunction":["AOS"],"hypervisorTypes":["AHV"]}}]`,
		"/api/clustermgmt/v4.0/config/storage-containers": `[{"containerExtId":"s1","name":"default"},{"containerExtId":"s2","name":"default"}]`,
		"/api/networking/v4.0/config/subnets":             `[{"extId":"n1","name":"vlan10"},{"extId":"n2","name":"uplink","isExternal":true}]`,
		"/api/vmm/v4.0/content/images":                    "[" + strings.Join(manyImages, ",") + "]",
		"/api/prism/v4.0/config/categories":               `[{"extId":"k1","key":"Environment","value":"Production"},{"extId":"k2","key":"AppType","value":"Kubernetes"}]`,
		// VPCs are not served: the account may not read them.
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := responses[r.URL.Path]
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)

			return
		}

		if r.URL.Query().Get("$page") != "0" {
			body = "[]"
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":` + body + `}`))
	}))
	t.Cleanup(server.Close)

	c := &v4Client{
		base: server.URL, apiKey: "test", http: server.Client(),
		vmm: "/api/vmm/v4.0", networking: "/api/networking/v4.0/config",
		cluster: "/api/clustermgmt/v4.0/config", prism: "/api/prism/v4.0/config",
	}

	inv := c.Inventory(context.Background())

	for name, check := range map[string]struct{ got, want []string }{
		"clusters":        {inv.Clusters, []string{"cluster-a", "cluster-b"}},
		"containers":      {inv.Containers, []string{"default"}},
		"subnets":         {inv.Subnets, []string{"vlan10"}},
		"category keys":   {inv.CategoryKeys, []string{"AppType", "Environment"}},
		"category values": {inv.CategoryValues, []string{"Kubernetes", "Production"}},
	} {
		if !slices.Equal(check.got, check.want) {
			t.Errorf("%s = %v, want %v", name, check.got, check.want)
		}
	}

	if inv.VPCs != nil || inv.Failed["VPCs"] == nil {
		t.Errorf("unreadable VPCs: list %v, error %v", inv.VPCs, inv.Failed["VPCs"])
	}

	if inv.Images != nil || inv.Failed["images"] == nil {
		t.Errorf("too many images: %d names, error %v", len(inv.Images), inv.Failed["images"])
	}
}
