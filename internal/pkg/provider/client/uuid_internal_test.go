// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsUUID(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]bool{
		"0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01":          true,
		"0B6F4D1E-8A8E-4D37-9D4E-1C2F0E7F9A01":          true,
		"":                                              false,
		"not-a-uuid":                                    false,
		"0b6f4d1e8a8e4d379d4e1c2f0e7f9a01":              false,
		"{0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01}":        false,
		"urn:uuid:0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01": false,
		"0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a0z":          false,
	} {
		if got := IsUUID(id); got != want {
			t.Errorf("IsUUID(%q) = %v, want %v", id, got, want)
		}
	}
}

// TestResolveUppercaseUUID checks that a UUID typed in uppercase finds the
// lowercase extId Prism reports.
func TestResolveUppercaseUUID(t *testing.T) {
	t.Parallel()

	const id = "0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01"

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/clustermgmt/v4.0/config/clusters/"+id {
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"extId":"` + id + `","name":"c1","config":{"clusterFunction":["AOS"],"hypervisorTypes":["AHV"]}}}`))
	}))
	t.Cleanup(server.Close)

	c := &v4Client{base: server.URL, apiKey: "test", cluster: "/api/clustermgmt/v4.0/config", http: server.Client()}

	got, err := c.ResolveCluster(context.Background(), Selector{UUID: "0B6F4D1E-8A8E-4D37-9D4E-1C2F0E7F9A01"})
	if err != nil {
		t.Fatalf("ResolveCluster: %v", err)
	}

	if got != id {
		t.Errorf("ResolveCluster = %q, want %q", got, id)
	}
}
