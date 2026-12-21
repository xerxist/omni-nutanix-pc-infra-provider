// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package provider

import (
	"encoding/base64"
	"fmt"
	"net/netip"

	talosconfig "github.com/siderolabs/talos/pkg/machinery/config"
	"github.com/siderolabs/talos/pkg/machinery/config/config"
	"github.com/siderolabs/talos/pkg/machinery/config/container"
	"github.com/siderolabs/talos/pkg/machinery/config/encoder"
	"github.com/siderolabs/talos/pkg/machinery/config/types/meta"
	"github.com/siderolabs/talos/pkg/machinery/config/types/network"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/resources"
)

const (
	networkConfigAnnotation = "nutanix.infra.sidero.dev/network-config"

	// Small enough that the saved documents stay far below Omni's 16KiB
	// annotation limit.
	maxNetworkServers = 8
	maxHostNameLength = 253
)

// hasNetworkConfig reports whether the machine class sets DNS or time servers.
func (d *Data) hasNetworkConfig() bool {
	return len(d.Nameservers) > 0 || len(d.SearchDomains) > 0 || len(d.TimeServers) > 0
}

func (d *Data) validateNetworkConfig() error {
	for field, list := range map[string][]string{"nameservers": d.Nameservers, "search_domains": d.SearchDomains, "time_servers": d.TimeServers} {
		if len(list) > maxNetworkServers {
			return fmt.Errorf("%s must contain at most %d entries", field, maxNetworkServers)
		}
	}
	for i, server := range d.Nameservers {
		if _, err := parseNameserver(server); err != nil {
			return fmt.Errorf("nameservers[%d]: %w", i, err)
		}
	}
	for i, domain := range d.SearchDomains {
		if !validHostName(domain) {
			return fmt.Errorf("search_domains[%d]: %q is not a domain name", i, domain)
		}
	}
	for i, server := range d.TimeServers {
		if !validHostName(server) {
			return fmt.Errorf("time_servers[%d]: %q is not a host name or IP address", i, server)
		}
	}
	return nil
}

func parseNameserver(server string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(server)
	if err != nil || addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
		return netip.Addr{}, fmt.Errorf("%q is not an IP address", server)
	}
	return addr.Unmap(), nil
}

// validHostName accepts a host name, a domain name or an IP address: no spaces,
// slashes or control characters, as in the form.
func validHostName(name string) bool {
	if name == "" || len(name) > maxHostNameLength {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == '/' || r == 0x7f {
			return false
		}
	}
	return true
}

// networkConfigDocuments returns the Talos ResolverConfig and TimeSyncConfig
// documents for the machine class, or nil when it sets neither.
func networkConfigDocuments(d *Data) ([]byte, error) {
	var docs []config.Document
	if len(d.Nameservers) > 0 || len(d.SearchDomains) > 0 {
		resolver := network.NewResolverConfigV1Alpha1()
		for _, server := range d.Nameservers {
			addr, err := parseNameserver(server)
			if err != nil {
				return nil, fmt.Errorf("nameservers: %w", err)
			}
			resolver.ResolverNameservers = append(resolver.ResolverNameservers, network.NameserverConfig{Address: meta.Addr{Addr: addr}})
		}
		resolver.ResolverSearchDomains.SearchDomains = append(resolver.ResolverSearchDomains.SearchDomains, d.SearchDomains...)
		docs = append(docs, resolver)
	}
	if len(d.TimeServers) > 0 {
		timeSync := network.NewTimeSyncConfigV1Alpha1()
		timeSync.TimeNTP = &network.NTPConfig{Servers: append([]string(nil), d.TimeServers...)}
		docs = append(docs, timeSync)
	}
	if len(docs) == 0 {
		return nil, nil
	}
	cfg, err := container.New(docs...)
	if err != nil {
		return nil, fmt.Errorf("build the network config: %w", err)
	}
	return cfg.EncodeBytes(encoder.WithComments(encoder.CommentsDisabled))
}

// checkNetworkConfigVersion rejects DNS and time servers for Talos versions
// that do not read the multi-document network config.
func checkNetworkConfigVersion(talosVersion string) error {
	contract, err := talosconfig.ParseContractFromVersion(talosVersion)
	if err != nil {
		return fmt.Errorf("parse Talos version: %w", err)
	}
	if !contract.MultidocNetworkConfigSupported() {
		return fmt.Errorf("nameservers, search_domains and time_servers need Talos v1.12 or newer, not %s", talosVersion)
	}
	return nil
}

// creationNetworkConfig returns the network documents for the config drive.
// They are saved with the creation intent, also when empty, so a retried
// creation sends the same payload even if the machine class changed since.
// A VM submitted without a saved snapshot was submitted without network
// documents, by a provider version before them or before the snapshot was
// always saved; it keeps that payload and never gets them added later.
func creationNetworkConfig(machine *resources.Machine, data *Data, talosVersion string) (string, error) {
	if snapshot, present := machine.Metadata().Annotations().Get(networkConfigAnnotation); present {
		if len(snapshot) > 16*1024 {
			return "", fmt.Errorf("persisted network config exceeds annotation limit")
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(snapshot)
		if err != nil || base64.StdEncoding.EncodeToString(raw) != snapshot {
			return "", fmt.Errorf("invalid persisted network config encoding")
		}
		return string(raw), nil
	}
	if _, submitted := machine.Metadata().Annotations().Get(createIntentAnnotation); submitted {
		return "", nil
	}
	var docs []byte
	if data.hasNetworkConfig() {
		if err := checkNetworkConfigVersion(talosVersion); err != nil {
			return "", err
		}
		var err error
		if docs, err = networkConfigDocuments(data); err != nil {
			return "", err
		}
	}
	snapshot := base64.StdEncoding.EncodeToString(docs)
	if len(snapshot) > 16*1024 {
		return "", fmt.Errorf("network config exceeds Omni's 16KiB annotation limit")
	}
	machine.Metadata().Annotations().Set(networkConfigAnnotation, snapshot)
	return string(docs), nil
}
