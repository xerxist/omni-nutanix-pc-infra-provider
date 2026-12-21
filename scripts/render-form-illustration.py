#!/usr/bin/env python3
"""Render docs/images/machineclass-form.svg from the provider schema.

The picture is an illustration of Omni's MachineClass form, not a screenshot:
Omni shows one row per schema property, in schema order, labelled with the
property's title; a "?" marks a description tooltip; list fields are framed
boxes with an Add button and no tooltip. Run it after changing the schema:

    python3 scripts/render-form-illustration.py
"""
import json
from pathlib import Path
from xml.sax.saxutils import escape

ROOT = Path(__file__).resolve().parents[1]
SCHEMA = ROOT / "cmd/omni-infra-provider-nutanix/data/schema.json"
OUTPUT = ROOT / "docs/images/machineclass-form.svg"

# Example values from the quickstart; anything else is shown empty.
EXAMPLE = {
    "cluster_name": "example-cluster",
    "container_name": "example-storage",
    "image_import": True,
    "initial_extensions": ["siderolabs/util-linux-tools"],
    "cpu": 1,
    "cores": 2,
    "memory_mb": 4096,
    "disk_gb": 40,
    "subnet_name": "example-vlan",
}

WIDTH = 960
PAD = 32
BG, PANEL, BORDER, INPUT = "#121216", "#1a1a1f", "#2c2c33", "#0f0f12"
TEXT, MUTED, FAINT = "#e8e8ea", "#9a9aa2", "#5f5f68"
ROW, LIST_HEADER, LIST_ITEM = 44, 52, 36


def text(x, y, value, size=13, fill=TEXT, weight=400, anchor="start"):
    return (f'<text x="{x}" y="{y}" font-size="{size}" fill="{fill}" font-weight="{weight}" '
            f'text-anchor="{anchor}">{escape(str(value))}</text>')


def rect(x, y, w, h, fill="none", stroke=BORDER, rx=5):
    return f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{rx}" fill="{fill}" stroke="{stroke}" stroke-width="1"/>'


def tooltip_marker(x, y):
    return (f'<circle cx="{x}" cy="{y}" r="7" fill="none" stroke="{MUTED}" stroke-width="1"/>'
            + text(x, y + 4, "?", size=10, fill=MUTED, weight=600, anchor="middle"))


def render():
    schema = json.loads(SCHEMA.read_text())
    required = set(schema.get("required", []))
    left, right = PAD + 16, WIDTH - PAD - 16
    body = []
    y = 150

    for key, prop in schema["properties"].items():
        label = prop.get("title", key) + (" *" if key in required else "")
        value = EXAMPLE.get(key)

        if prop.get("type") == "array":
            items = value or []
            height = LIST_HEADER + LIST_ITEM * len(items)
            body.append(rect(left, y + 8, right - left, height - 8))
            body.append(f'<rect x="{left + 6}" y="{y}" width="{len(label) * 6.6 + 10:.0f}" height="16" fill="{PANEL}"/>')
            body.append(text(left + 11, y + 12, label, size=12))
            body.append(rect(left + 12, y + 20, 56, 22, stroke=BORDER, rx=4))
            body.append(text(left + 40, y + 35, "+ Add", size=11, fill=MUTED, weight=500, anchor="middle"))
            for i, item in enumerate(items):
                iy = y + LIST_HEADER + LIST_ITEM * i
                body.append(f'<line x1="{left}" y1="{iy}" x2="{right}" y2="{iy}" stroke="{BORDER}"/>')
                body.append(rect(left + 40, iy + 6, right - left - 90, 24, fill=INPUT, stroke="#383840", rx=4))
                body.append(text(left + 50, iy + 22, item, size=12))
            y += height + 12
            continue

        body.append(text(left, y + 26, label, size=12, fill=MUTED))
        if prop.get("description"):
            body.append(tooltip_marker(left + len(label) * 6.4 + 14, y + 22))
        if prop.get("type") == "boolean":
            on = bool(value)
            body.append(rect(right - 40, y + 12, 36, 20, fill="#fb6e2a" if on else INPUT, stroke="#383840", rx=10))
            body.append(f'<circle cx="{right - 14 if on else right - 30}" cy="{y + 22}" r="7" fill="{TEXT}"/>')
        else:
            body.append(rect(right - 260, y + 8, 260, 28, fill=INPUT, stroke="#383840"))
            if value is not None:
                body.append(text(right - 250, y + 27, value))
        body.append(f'<line x1="{left}" y1="{y + ROW}" x2="{right}" y2="{y + ROW}" stroke="{BORDER}"/>')
        y += ROW

    height = y + 40
    head = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{WIDTH}" height="{height}" viewBox="0 0 {WIDTH} {height}" '
        "font-family=\"Inter, -apple-system, 'Segoe UI', Helvetica, Arial, sans-serif\">",
        "<title>Illustration of the Omni MachineClass form for the nutanix-pc provider</title>",
        f'<rect width="{WIDTH}" height="{height}" fill="{BG}"/>',
        text(PAD, 44, "Create Machine Class", size=18, weight=600),
        text(WIDTH - PAD, 44, "Illustration generated from schema.json", size=11, fill=FAINT, anchor="end"),
        text(PAD, 84, "Infrastructure Provider", size=12, fill=MUTED),
        text(PAD + 180, 84, "Nutanix Prism Central (nutanix-pc)", size=13, weight=600),
        rect(PAD, 110, WIDTH - 2 * PAD, height - 130, fill=PANEL),
        text(PAD + 16, 136, "Provider Data", size=14, weight=600),
    ]
    OUTPUT.write_text("\n".join(head + body + ["</svg>"]) + "\n")


if __name__ == "__main__":
    render()
