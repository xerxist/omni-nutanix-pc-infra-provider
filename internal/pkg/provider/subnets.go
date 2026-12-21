// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/siderolabs/omni/client/pkg/infra/provision"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/resources"
)

const subnetsAnnotation = "nutanix.infra.sidero.dev/subnet-uuids"

// Freeze NIC order and identity with the create intent. Reusing the request
// ID must not rebind a NIC if a subnet name has since been reused in Prism.
func (p *Provisioner) creationSubnets(ctx context.Context, machine *resources.Machine, data *Data, cluster string) ([]string, error) {
	annotations := machine.Metadata().Annotations()
	intent, submitted := annotations.Get(createIntentAnnotation)
	raw, frozen := annotations.Get(subnetsAnnotation)
	var ids []string
	if frozen {
		if len(raw) > 16*1024 || json.Unmarshal([]byte(raw), &ids) != nil || len(ids) != 1+len(data.AdditionalNICs) {
			return nil, fmt.Errorf("invalid persisted subnet list or changed NIC count; refusing replay")
		}
	} else {
		if intent == subnetCreateIntent {
			return nil, fmt.Errorf("subnet snapshot missing after creation intent; refusing reselection")
		}
		primary, err := p.c.ResolveSubnet(ctx, data.subnet(cluster))
		if err != nil {
			return nil, provision.NewRetryErrorf(vmRetry, "resolve primary subnet: %w", err)
		}
		ids = append(ids, primary)
		for i, nic := range data.AdditionalNICs {
			id, err := p.c.ResolveSubnet(ctx, nic.subnet(cluster))
			if err != nil {
				return nil, provision.NewRetryErrorf(vmRetry, "resolve additional_nics[%d]: %w", i, err)
			}
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if !client.IsUUID(id) || id == uuid.Nil.String() {
			return nil, fmt.Errorf("invalid subnet UUID; refusing VM creation")
		}
	}
	// Legacy requests have no snapshot. Keep the existing lookup behavior
	// without presenting a new resolution as evidence of the original request.
	if !frozen && !submitted {
		encoded, err := json.Marshal(ids)
		if err != nil || len(encoded) > 16*1024 {
			return nil, fmt.Errorf("subnet snapshot exceeds annotation limit")
		}
		annotations.Set(subnetsAnnotation, string(encoded))
	}
	return ids, nil
}
