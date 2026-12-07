# Package 7 Completion Report: Windows Privileged Service & Wintun

**Date:** 2026-12-07
**Status:** **Done in code & build** (requires Administrator/SCM install for live Wintun elevation test)

## Summary

Built the Windows NEXUS privileged service, Wintun `PacketDevice` adapter, authenticated loopback IPC controller, split-default routing + IPv6 leak block + Kill Switch firewall rules with rollback, behind `NEXUS_WINDOWS_ENABLED` (default off). Zero new `go.mod` dependencies (`golang.zx2c4.com/wintun` and `golang.zx2c4.com/wireguard/tun` were already present).

## Files Added
- `transport-manager/nexus/connectip/tun_windows.go` — `OpenWintun` / `OpenWintunPacketDevice` wrapping `wireguard/tun.CreateTUN` (`//go:build windows`).
- `transport-manager/nexus/winservice/controller.go` — `Controller` state machine (`Disconnected -> Preparing -> Authenticating -> Verifying -> Connected`), feature-flag gate, `DialLadder`, verified-egress gate, authenticated loopback IPC (`/status`, `/connect`, `/disconnect`).
- `transport-manager/nexus/winservice/policy_windows.go` — `WindowsBackend` applying Wintun IP/DNS (`netsh`), split default routes (`0.0.0.0/1`, `128.0.0.0/1`), IPv6 outbound block, optional Kill Switch firewall rules, and deterministic `rollback()`.
- `transport-manager/nexus/winservice/controller_test.go` — `TestControllerFeatureFlagVerifyAndRollback`.
- `transport-manager/cmd/nexus-windows-service/main_windows.go` — Windows SCM (`svc.Run`) + `-foreground` binary entrypoint.

## Test & Build Evidence
- `go test -count=1 -v ./nexus/winservice`: **PASS** (`4.477s` — verifies disabled-by-default flag, rollback on `VerifyEgress` failure, 401 without IPC token, `Connected` only after egress check, and rollback on disconnect).
- `go build ./cmd/nexus-windows-service` -> `nexus-windows-service.exe`: **PASS** (0 errors).

## Rollback
- `NEXUS_WINDOWS_ENABLED` defaults to `false`. Stopping the service calls `ctrl.Disconnect()`, which deletes the added routes and Windows Firewall rules.
