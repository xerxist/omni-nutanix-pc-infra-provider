// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package provider

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/siderolabs/omni/client/pkg/infra/provision"
	"github.com/siderolabs/omni/client/pkg/omni/resources/infra"
	"go.uber.org/zap"

	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/client"
	"github.com/xerxist/omni-nutanix-pc-infra-provider/internal/pkg/provider/resources"
)

const testVMID = "ba363689-ddaf-449f-8856-c09e1d91e215"
const testOtherID = "d26b00e4-16d2-48b0-9347-e3aa2799dc0d"

var errAbsent = errors.New("not found")

type lifecycleClient struct {
	client.Client
	vm            client.VM
	after         func(*client.VM)
	missingAction string
	foreignTask   string
	deleted       bool
	reads         int
	subnets       []string
}

func (c *lifecycleClient) ResolveSubnet(_ context.Context, _ client.SubnetSelector) (string, error) {
	id := c.subnets[0]
	c.subnets = c.subnets[1:]
	return id, nil
}
func (c *lifecycleClient) GetVM(_ context.Context, id string) (*client.VM, error) {
	c.reads++
	if c.deleted {
		return nil, errAbsent
	}
	vm := c.vm
	return &vm, nil
}
func (c *lifecycleClient) IsNotFound(err error) bool { return errors.Is(err, errAbsent) }
func (c *lifecycleClient) PowerOffVM(_ context.Context, vm *client.VM) (string, error) {
	if c.missingAction == "off" {
		return "", errAbsent
	}
	c.vm.PowerState = "OFF"
	c.vm.ETag = "fresh"
	if c.after != nil {
		c.after(&c.vm)
	}
	return "off", nil
}
func (c *lifecycleClient) DeleteVM(_ context.Context, vm *client.VM) (string, error) {
	if c.missingAction == "delete" {
		return "", errAbsent
	}
	if vm.ETag != "fresh" {
		return "", errors.New("stale ETag")
	}
	c.deleted = true
	return "delete", nil
}
func (c *lifecycleClient) WaitTask(_ context.Context, id string) (client.TaskResult, error) {
	vm := testVMID
	if c.foreignTask == id {
		vm = testOtherID
	}
	return client.TaskResult{State: client.TaskSucceeded, VMUUID: vm}, nil
}

func TestTeardownRechecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                     string
		after                    func(*client.VM)
		missing, foreign         string
		wantDeleted, wantSuccess bool
	}{
		{name: "owned VM disappears", wantDeleted: true, wantSuccess: true},
		{name: "action 404 but VM exists", missing: "off"},
		{name: "delete 404 but VM exists", missing: "delete"},
		{name: "foreign power task", foreign: "off"},
		{name: "foreign deletion task", foreign: "delete", wantDeleted: true},
		{name: "still on", after: func(vm *client.VM) { vm.PowerState = "ON" }},
		{name: "identity changed", after: func(vm *client.VM) { vm.UUID = testOtherID }},
		{name: "BIOS changed", after: func(vm *client.VM) { vm.BIOSUUID = "another" }},
		{name: "migration started", after: func(vm *client.VM) { vm.CrossClusterMigrationInFlight = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := resources.NewMachine("ns", "worker")
			m.TypedSpec().Value.VmUuid = testVMID
			m.Metadata().Annotations().Set(biosAnnotation, "bios")
			m.Metadata().Annotations().Set(clusterAnnotation, "cluster")
			c := &lifecycleClient{vm: client.VM{UUID: testVMID, Name: "worker", BIOSUUID: "bios", ClusterUUID: "cluster", PowerState: "ON", ETag: "initial"}, after: tc.after, missingAction: tc.missing, foreignTask: tc.foreign}
			err := NewProvisioner(c).Deprovision(t.Context(), zap.NewNop(), m, infra.NewMachineRequest("worker"))
			if (err == nil) != tc.wantSuccess || c.deleted != tc.wantDeleted {
				t.Fatalf("deleted=%t err=%v", c.deleted, err)
			}
			switch tc.missing {
			case "off":
				if c.reads != 2 {
					t.Fatal("missing power-off confirmation GET")
				}
			case "delete":
				if c.reads != 3 {
					t.Fatal("missing delete confirmation GET")
				}
			}
		})
	}
}

func TestFrozenSubnets(t *testing.T) {
	t.Parallel()
	m := resources.NewMachine("ns", "worker")
	c := &lifecycleClient{subnets: []string{testVMID, testOtherID}}
	p := NewProvisioner(c)
	data := &Data{SubnetName: "primary", AdditionalNICs: []AdditionalNIC{{SubnetName: "secondary"}}}
	resolve := func() ([]string, error) { return p.creationSubnets(t.Context(), m, data, "cluster") }
	ids, err := resolve()
	if err != nil || !slices.Equal(ids, []string{testVMID, testOtherID}) {
		t.Fatalf("initial NICs: %v %v", ids, err)
	}
	m.Metadata().Annotations().Set(createIntentAnnotation, subnetCreateIntent)
	data.SubnetName = "replacement"
	data.AdditionalNICs[0].SubnetName = "different"
	if replay, err := resolve(); err != nil || !slices.Equal(ids, replay) {
		t.Fatalf("replay: %v %v", replay, err)
	}
	m.Metadata().Annotations().Set(subnetsAnnotation, `["invalid","invalid"]`)
	if _, err = resolve(); err == nil {
		t.Fatal("malformed subnet IDs accepted")
	}
	m.Metadata().Annotations().Delete(subnetsAnnotation)
	if _, err = resolve(); err == nil {
		t.Fatal("missing snapshot accepted")
	}
	m.Metadata().Annotations().Set(createIntentAnnotation, uefiCreateIntent)
	c.subnets = []string{testVMID, testOtherID}
	if _, err = resolve(); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Metadata().Annotations().Get(subnetsAnnotation); ok {
		t.Fatal("legacy submission backfilled")
	}
}

func TestForeignProvisionTask(t *testing.T) {
	t.Parallel()
	m := resources.NewMachine("ns", "worker")
	m.Metadata().Annotations().Set(biosAnnotation, testVMID)
	state := m.TypedSpec().Value
	state.VmUuid = testVMID
	pctx := provision.NewContext(infra.NewMachineRequest("worker"), infra.NewMachineRequestStatus("worker"), m, provision.ConnectionParams{}, nil, nil)
	c := &lifecycleClient{foreignTask: "other"}
	p := NewProvisioner(c)
	state.CreateTaskUuid = "other"
	if err := p.stepCreateVM(t.Context(), zap.NewNop(), pctx); err == nil || state.VmUuid != testVMID || c.reads != 0 {
		t.Fatalf("foreign creation result was used: %v", err)
	}
	state.CreateTaskUuid = ""
	state.PowerOnTaskUuid = "other"
	if err := p.stepPowerOnVM(t.Context(), zap.NewNop(), pctx); err == nil || c.reads != 0 {
		t.Fatalf("foreign power result was used: %v", err)
	}
}
