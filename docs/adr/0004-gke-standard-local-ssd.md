# ADR 0004: GKE Standard with a Local SSD node pool

Status: Accepted · Date: 2026-10-05 · Owner: Kavan (S4 Platform, Ops & Cost)

## Problem

The stream processor keeps per-trace state on local disk (Pebble, sprint S4). ClickHouse wants fast local disk too.
GKE Autopilot can't give Local SSD on most compute classes.

## Decision

- **GKE Standard**, zonal (`us-central1-a`) to keep the free-tier control plane.
- Node pool `general`: e2-standard-4, autoscale 1–3. Receivers, query, console, control plane.
- Node pool `localssd`: n2-standard-8 with 1 Local SSD, autoscale **0**–4, tainted `clew/localssd=true:NoSchedule`.
  Only the processor and ClickHouse tolerate it. Scales to zero when no load test is running.
- Fallback (risk 2): if GKE isn't stable for daily deploys by **Oct 15**, move to a managed instance group and say so in the report.

## Cost controls (risk 6)

- Budget alerts at 50 / 75 / 90% (Terraform `google_billing_budget`).
- The full load-test stack (3 Redpanda brokers, ClickHouse 2×2) is created for a run and destroyed after.
  A 3-broker Redpanda cluster left on is ≈ $665/month by itself.
- Dev runs on one broker and one ClickHouse node.

## Not chosen

| Option | Why not |
|---|---|
| Autopilot | No Local SSD for the state store |
| Regional cluster | Paid control plane; we don't need multi-zone until M6 |
| Plain VMs (like the 273 system) | No autoscaling, no rolling deploys; that's what we're leaving |
