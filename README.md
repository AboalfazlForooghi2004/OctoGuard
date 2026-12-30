# OctoGuard

**Fair connections. Resilient clouds.**

Experimental tenant-aware connection tracking resource management for Linux, Open vSwitch and OpenStack.

## Status
Research prototype. No production safety or performance guarantees yet.

## Problem
Shared conntrack capacity can allow one tenant to affect others. Existing OVS zone limits are useful primitives but do not by themselves provide a shared project-wide budget.

## Approach
Start with a deterministic, offline quota planner, then validate OVS enforcement in an isolated VM. Never evict active connections automatically. Dynamic borrowing, distributed coordination and OVN integration are future work.

## Development
Run `go test ./...` once the planner is installed. See `docs/design.md` for assumptions and validation gates.
