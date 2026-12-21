// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package client

import (
	"context"
	"fmt"
	"slices"
)

// maxInventoryNames bounds one name list. A longer list is left out rather than
// cut short: a dropdown that misses a name would reject a valid machine class.
const maxInventoryNames = 5000

// Inventory holds the names the machine class form offers. A nil list could not
// be read; Failed says why.
type Inventory struct {
	Clusters, Containers, Subnets, VPCs, Images []string
	CategoryKeys, CategoryValues                []string
	Failed                                      map[string]error
}

// Inventory reads the names of the objects a machine class can select by name.
// Each list is read on its own, so one that the account may not read only
// leaves out that list. The filters match the name lookups during provisioning.
func (c *v4Client) Inventory(ctx context.Context) *Inventory {
	inv := &Inventory{Failed: map[string]error{}}

	read := func(kind string, target *[]string, fetch func() ([]string, error)) {
		names, err := fetch()
		if err == nil && len(names) > maxInventoryNames {
			err = fmt.Errorf("more than %d names", maxInventoryNames)
		}
		if err != nil {
			inv.Failed[kind] = err
			return
		}
		*target = sortedNames(names)
	}

	read("clusters", &inv.Clusters, func() ([]string, error) {
		entities, err := list[entity](ctx, c, c.cluster+"/clusters", "")
		return entityNames(entities, isAHVCluster), err
	})
	read("storage containers", &inv.Containers, func() ([]string, error) {
		entities, err := list[entity](ctx, c, c.cluster+"/storage-containers", "")
		return entityNames(entities, nil), err
	})
	read("subnets", &inv.Subnets, func() ([]string, error) {
		entities, err := list[entity](ctx, c, c.networking+"/subnets", "")
		return entityNames(entities, func(e entity) bool { return !e.IsExternal }), err
	})
	read("VPCs", &inv.VPCs, func() ([]string, error) {
		entities, err := list[entity](ctx, c, c.networking+"/vpcs", "")
		return entityNames(entities, nil), err
	})
	read("images", &inv.Images, func() ([]string, error) {
		images, err := list[image](ctx, c, c.vmm+"/content/images", "")
		names := make([]string, 0, len(images))
		for _, img := range images {
			names = append(names, img.Name)
		}
		return names, err
	})

	categories, err := list[category](ctx, c, c.prism+"/categories", "")
	if err == nil && len(categories) > maxInventoryNames {
		err = fmt.Errorf("more than %d categories", maxInventoryNames)
	}
	if err != nil {
		inv.Failed["categories"] = err
	} else {
		keys := make([]string, 0, len(categories))
		values := make([]string, 0, len(categories))
		for _, cat := range categories {
			keys = append(keys, cat.Key)
			values = append(values, cat.Value)
		}
		inv.CategoryKeys, inv.CategoryValues = sortedNames(keys), sortedNames(values)
	}

	return inv
}

// isAHVCluster matches the clusters ResolveCluster accepts: AHV, and not the
// Prism Central cluster itself.
func isAHVCluster(e entity) bool {
	if slices.Contains(e.Config.Functions, "PRISM_CENTRAL") {
		return false
	}
	return slices.Contains(e.Config.Hypervisors, "AHV")
}

func entityNames(entities []entity, keep func(entity) bool) []string {
	names := make([]string, 0, len(entities))
	for _, e := range entities {
		if keep == nil || keep(e) {
			names = append(names, e.Name)
		}
	}
	return names
}

// sortedNames returns the non-empty names, sorted and without duplicates.
func sortedNames(names []string) []string {
	out := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == "" })
	slices.Sort(out)
	return slices.Compact(out)
}
