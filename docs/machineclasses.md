# MachineClass configuration

Create a MachineClass in Omni targeting provider ID **`nutanix-pc`**. Its provider
data describes a **new allocation**, not a mutable VM specification. Submitted
creation/image/storage intent is frozen; editing a class does not update existing
machines. Example resources are in [`deploy/examples/`](../deploy/examples/).

![MachineClass form for the nutanix-pc provider](images/machineclass-form.svg)

*Illustration, not a screenshot: generated from the provider's
[schema](../cmd/omni-infra-provider-nutanix/data/schema.json) by
[`scripts/render-form-illustration.py`](../scripts/render-form-illustration.py), filled
with the quickstart's example values. Layout and styling in your Omni version may differ.*

Omni's form has no sections, so the fields are ordered in groups (Placement, Image,
Hardware, Network, Prism) and each label starts with its group name. List fields carry
an example in their label, as Omni shows no help text for them; the other fields show
their help text in a tooltip. A field that is cleared again counts as not set.

### Dropdowns

The provider reads the names in Prism Central at start and every 5 minutes after, and
offers them as dropdowns in the form:

| Field | Names offered |
| --- | --- |
| Cluster name | AHV clusters, without the Prism Central cluster |
| Storage container name | Storage containers of all clusters |
| Image name | Images |
| Subnet name, also for additional NICs | Subnets, without external VPC uplinks |
| VPC name, also for additional NICs | VPCs |
| Category key and value | Category keys and values |

Each name dropdown starts with an empty entry, for when the UUID field is used instead.
The UUID fields stay free text. Omni checks a MachineClass against these lists when it
is saved, so a name that no longer exists in Prism Central is refused there.

A list the provider's Prism account may not read, or one with more than 5000 names, is
left out: that field stays free text, and the provider logs a warning once. Without
VPC or category read access, for example, those fields stay free text. With
`FORM_DROPDOWNS=false` all fields stay free text.

Everyone who can edit MachineClasses in Omni sees these names. To limit what they
see, limit what the provider's Prism account can read, which is good practice anyway;
see [Prism Central credentials](prism-permissions.md).

## Required sizing and placement

| Field | Meaning |
| --- | --- |
| `cpu` | CPU sockets, at least 1. Total vCPUs = `cpu * cores`. |
| `cores` | Cores per socket, at least 1. |
| `memory_mb` | Memory in MiB, at least 512. Choose a size appropriate for Talos/Kubernetes. |
| `disk_gb` | Boot disk in GiB, at least 5 and no smaller than the image. |
| `cluster_name` / `cluster_uuid` | Target registered AHV cluster. |
| `container_name` / `container_uuid` | Required destination storage container in that cluster. |
| `subnet_name` / `subnet_uuid` | Primary VLAN/overlay guest subnet. |
| `image_name` / `image_uuid` | Manual Talos OpenStack DISK_IMAGE, unless automatic import is enabled. |

Use at least one selector in each required pair. Prefer UUIDs for stable placement;
names must resolve unambiguously in the selected scope. When both name and UUID are
supplied, they must refer to the same object. Write UUIDs in the standard
36-character form, such as `0b6f4d1e-8a8e-4d37-9d4e-1c2f0e7f9a01`, in any letter case.
Braces, a `urn:uuid:` prefix and UUIDs without dashes are rejected. Use the Prism Central origin, not a
Prism Element endpoint, in the provider's runtime configuration.

Manual images must support UEFI, match the requested Talos version/extensions and
be available in the selected cluster. To use Factory instead, set `image_import: true`,
clear both manual image selectors and enable provider-wide `IMAGE_IMPORT_ENABLED`.
Optional `initial_extensions` are official names without tags/digests. See
[images and extensions](image-import.md).

## Storage and boot

New VMs use UEFI, disk/CDROM/network boot order and Secure Boot disabled. A destination
container preference on an image clone is not a placement guarantee. Before first
power-on, the provider verifies every required backing disk and migrates mismatched
boot/data/generated config-drive disks to the destination container. Missing metadata,
in-flight migration or changed inventory blocks power-on rather than dropping a disk
or changing guest media.

Optional raw disks:

```yaml
additional_disks:
  - size: 100
  - size: 200
```

Each size is GiB, at least 1; the list is bounded to 1023 entries. All disks are
**ephemeral**: deleted with the VM and not preserved on replacement. Storage placement
cannot be disabled for new requests; do not add retired `migrate_disks` fields.

## Networking

For VLAN-backed guests, omit VPC selectors. Overlay guest subnets can use
`vpc_name`/`vpc_uuid` to narrow the primary subnet selection. External VPC uplinks are
not guest networks. Additional NICs have independent subnet/VPC selectors:

```yaml
additional_nics:
  - subnet_name: example-secondary-vlan
  - subnet_name: example-overlay
    vpc_name: example-vpc
```

Starting with v2.1.2, new creation intents record the resolved primary and additional
subnet UUIDs in NIC order. Retries reuse those UUIDs even if a subnet name is
reassigned. Earlier in-flight requests keep their original lookup behavior.
Finish pending creations before downgrading, as older providers cannot replay
the new creation intent.

The provider attaches to existing networks. It does not configure subnets, DHCP,
DNS, NAT, routes, floating IPs or VLAN trunks. Guest routing/default routes and Flow
rules must permit Omni bootstrap and intended cluster traffic. When Omni uses HTTPS
SideroLink tunneling, select **Tunnel Enabled** in the MachineClass.

### DNS and time servers

DNS servers, search domains and time (NTP) servers are set per MachineClass, up to
8 of each. They replace what DHCP hands out, and need Talos 1.12 or newer:

```yaml
nameservers:
  - 10.0.10.2
search_domains:
  - example.com
time_servers:
  - ntp.example.com
  - 10.0.10.3
```

Set time servers on networks without internet access. Without them Talos uses
`time.cloudflare.com` and waits at boot until the time is synced.

The provider writes these settings into the VM's config drive, so the first boot
already uses them, and into the Omni config patch `002-network-<machine request>`,
so the installed system keeps them. Like the VM description, they are fixed when the
VM is created: changing the MachineClass affects new machines only.

## Prism categories and VM descriptions

Select existing category definitions by UUID or key/value, up to 256 entries:

```yaml
description: "Omni-managed Talos node"
categories:
  - key: AppType
    value: Kubernetes
  - key: Environment
    value: Development
```

These fictional definitions must exist in your environment. Categories can activate
existing Flow security policies; the provider does not create/update categories or
policies. Provisioning permissions must also authorize category use in VM creation.

`description` is optional literal text, up to 2048 Unicode characters. It supports
multiline values, has no template expansion, is frozen for creation/replay and does
not update an existing VM.

## GPU profiles

Use exact, case-sensitive physical GPU/vGPU catalog names in the selected cluster:

```yaml
gpu:
  - "<exact-profile-name>"
```

One entry requests one GPU; repeat names to request identical GPUs. At most 16 names,
128 bytes each, without control characters. Names must resolve unambiguously across
the physical and virtual catalogs. The provider freezes the resolved device ID,
vendor and mode; it does not choose another profile or omit GPUs on failure.

Prism/AHV enforce availability and placement; catalog visibility is not a capacity
reservation. Configure Talos GPU extensions/drivers and Kubernetes device plugins
separately. Read/use permissions are described in [Prism permissions](prism-permissions.md).
Do not use the retired explicit-ID `gpus` field in new classes.
