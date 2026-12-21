// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package provider

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/siderolabs/talos/pkg/machinery/config/configloader"
	"github.com/siderolabs/talos/pkg/machinery/config/container"
	"github.com/siderolabs/talos/pkg/machinery/config/encoder"
	"github.com/siderolabs/talos/pkg/machinery/config/types/meta"
	"github.com/siderolabs/talos/pkg/machinery/config/types/network"
	"github.com/siderolabs/talos/pkg/machinery/config/types/siderolink"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/resources"
)

func testJoinConfig(t *testing.T) string {
	t.Helper()

	link := siderolink.NewConfigV1Alpha1()
	u, err := url.Parse("https://omni.example.com?jointoken=secret")
	if err != nil {
		t.Fatal(err)
	}
	link.APIUrlConfig = meta.URL{URL: u}

	cfg, err := container.New(link)
	if err != nil {
		t.Fatal(err)
	}

	out, err := cfg.EncodeBytes(encoder.WithComments(encoder.CommentsDisabled))
	if err != nil {
		t.Fatal(err)
	}

	return string(out)
}

func TestNetworkConfigDocuments(t *testing.T) {
	t.Parallel()

	data := &Data{
		Nameservers:   []string{"10.0.10.2", "2001:db8::53"},
		SearchDomains: []string{"example.com"},
		TimeServers:   []string{"ntp.example.com", "10.0.10.3"},
	}
	if err := data.validateNetworkConfig(); err != nil {
		t.Fatal(err)
	}

	docs, err := networkConfigDocuments(data)
	if err != nil {
		t.Fatal(err)
	}

	joined, err := joinConfigWith(testJoinConfig(t), string(docs), "network")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := configloader.NewFromBytes([]byte(joined))
	if err != nil {
		t.Fatalf("Talos cannot read the combined config: %v", err)
	}

	var kinds []string
	for _, doc := range cfg.Documents() {
		kinds = append(kinds, doc.Kind())

		switch d := doc.(type) {
		case *network.ResolverConfigV1Alpha1:
			if len(d.ResolverNameservers) != 2 || d.ResolverNameservers[1].Address.String() != "2001:db8::53" {
				t.Errorf("nameservers = %v", d.ResolverNameservers)
			}
			if !slices.Equal(d.ResolverSearchDomains.SearchDomains, []string{"example.com"}) {
				t.Errorf("search domains = %v", d.ResolverSearchDomains.SearchDomains)
			}
		case *network.TimeSyncConfigV1Alpha1:
			if d.TimeNTP == nil || !slices.Equal(d.TimeNTP.Servers, data.TimeServers) {
				t.Errorf("time servers = %+v", d.TimeNTP)
			}
		}
	}

	for _, kind := range []string{siderolink.Kind, network.ResolverKind, network.TimeSyncKind} {
		if !slices.Contains(kinds, kind) {
			t.Errorf("combined config has %v, missing %s", kinds, kind)
		}
	}
}

func TestNetworkConfigOnlyTimeServers(t *testing.T) {
	t.Parallel()

	docs, err := networkConfigDocuments(&Data{TimeServers: []string{"ntp.example.com"}})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(docs), network.ResolverKind) || !strings.Contains(string(docs), network.TimeSyncKind) {
		t.Errorf("documents:\n%s", docs)
	}

	if docs, err := networkConfigDocuments(&Data{}); err != nil || docs != nil {
		t.Errorf("no settings: %q, %v", docs, err)
	}
}

func TestValidateNetworkConfig(t *testing.T) {
	t.Parallel()

	for name, data := range map[string]Data{
		"nameserver is a name":    {Nameservers: []string{"dns.example.com"}},
		"nameserver with a zone":  {Nameservers: []string{"fe80::1%eth0"}},
		"nameserver 0.0.0.0":      {Nameservers: []string{"0.0.0.0"}},
		"empty search domain":     {SearchDomains: []string{""}},
		"time server with a path": {TimeServers: []string{"ntp.example.com/x"}},
		"time server with space":  {TimeServers: []string{"ntp example"}},
		"too many time servers":   {TimeServers: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
	} {
		if err := data.validateNetworkConfig(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckNetworkConfigVersion(t *testing.T) {
	t.Parallel()

	for version, ok := range map[string]bool{"v1.11.5": false, "v1.12.0": true, "1.13.2": true} {
		if err := checkNetworkConfigVersion(version); (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok=%v", version, err, ok)
		}
	}
}

// TestCreationNetworkConfigIsFrozen checks that a retried creation sends the
// documents saved with the creation intent, even if the machine class changed.
func TestCreationNetworkConfigIsFrozen(t *testing.T) {
	t.Parallel()

	machine := resources.NewMachine("ns", "m1")

	first, err := creationNetworkConfig(machine, &Data{TimeServers: []string{"ntp1.example.com"}}, "v1.12.0")
	if err != nil || !strings.Contains(first, "ntp1.example.com") {
		t.Fatalf("first: %q, %v", first, err)
	}

	machine.Metadata().Annotations().Set(createIntentAnnotation, uefiCreateIntent)

	again, err := creationNetworkConfig(machine, &Data{TimeServers: []string{"ntp2.example.com"}}, "v1.12.0")
	if err != nil || again != first {
		t.Errorf("retry: %q, %v; want the saved documents", again, err)
	}

	// A machine whose class had no settings saves an empty snapshot, so servers
	// added to the class during a retried creation do not change its payload.
	plain := resources.NewMachine("ns", "m4")

	if got, err := creationNetworkConfig(plain, &Data{}, "v1.12.0"); err != nil || got != "" {
		t.Fatalf("no settings: %q, %v", got, err)
	}

	if _, saved := plain.Metadata().Annotations().Get(networkConfigAnnotation); !saved {
		t.Error("no settings: no snapshot saved")
	}

	plain.Metadata().Annotations().Set(createIntentAnnotation, uefiCreateIntent)

	if got, err := creationNetworkConfig(plain, &Data{TimeServers: []string{"ntp.example.com"}}, "v1.12.0"); err != nil || got != "" {
		t.Errorf("servers added during a retry: %q, %v; want the empty saved snapshot", got, err)
	}

	// A VM submitted without a snapshot, by an earlier provider version, keeps
	// its payload without network documents, even if the class has them now.
	old := resources.NewMachine("ns", "m2")
	old.Metadata().Annotations().Set(createIntentAnnotation, uefiCreateIntent)

	if got, err := creationNetworkConfig(old, &Data{TimeServers: []string{"ntp.example.com"}}, "v1.12.0"); err != nil || got != "" {
		t.Errorf("earlier VM, class with servers: %q, %v", got, err)
	}

	// Too old a Talos is refused before anything is saved.
	young := resources.NewMachine("ns", "m3")
	if _, err := creationNetworkConfig(young, &Data{TimeServers: []string{"ntp.example.com"}}, "v1.11.5"); err == nil {
		t.Error("Talos 1.11: accepted")
	}

	if _, saved := young.Metadata().Annotations().Get(networkConfigAnnotation); saved {
		t.Error("Talos 1.11: documents saved")
	}
}
