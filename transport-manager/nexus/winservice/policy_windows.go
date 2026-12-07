//go:build windows

package winservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os/exec"
	"strings"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

const (
	fwRuleBlockIPv6 = "NEVERDARK-NEXUS-Block-IPv6"
	fwRuleKillOut   = "NEVERDARK-NEXUS-KillSwitch"
	fwRuleAllowGW   = "NEVERDARK-NEXUS-Allow-Gateway"
	egressCheckURL  = "https://api.otsi.cc/v1/egress"
)

// WindowsBackend implements TunnelBackend using Wintun, netsh/route, and Windows Firewall.
type WindowsBackend struct{}

func (b *WindowsBackend) OpenAdapter(name string, mtu int) (PacketReadWriteCloser, error) {
	return connectip.OpenWintunPacketDevice(name, mtu)
}

func (b *WindowsBackend) ApplyPolicy(ifName string, assignedIP, gatewayIP netip.Addr, dnsServer string, killSwitch bool) (func() error, error) {
	var rollbacks []func()

	rollback := func() error {
		for i := len(rollbacks) - 1; i >= 0; i-- {
			rollbacks[i]()
		}
		return nil
	}

	// 1. Assign IPv4 address + DNS to the Wintun interface.
	if out, err := runCmd("netsh", "interface", "ip", "set", "address",
		fmt.Sprintf("name=%s", ifName), "static", assignedIP.String(), "255.255.255.255"); err != nil {
		return nil, fmt.Errorf("netsh set address (%s): %w", out, err)
	}
	if out, err := runCmd("netsh", "interface", "ip", "set", "dns",
		fmt.Sprintf("name=%s", ifName), "static", dnsServer); err != nil {
		_ = rollback()
		return nil, fmt.Errorf("netsh set dns (%s): %w", out, err)
	}

	// 2. Route split default (0.0.0.0/1 and 128.0.0.0/1) through Wintun.
	_, _ = runCmd("route", "add", "0.0.0.0", "mask", "128.0.0.0", assignedIP.String(), "metric", "5")
	_, _ = runCmd("route", "add", "128.0.0.0", "mask", "128.0.0.0", assignedIP.String(), "metric", "5")
	rollbacks = append(rollbacks, func() {
		_, _ = runCmd("route", "delete", "0.0.0.0", "mask", "128.0.0.0")
		_, _ = runCmd("route", "delete", "128.0.0.0", "mask", "128.0.0.0")
	})

	// 3. Block IPv6 outbound leaks via Windows Firewall.
	_, _ = runCmd("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+fwRuleBlockIPv6, "dir=out", "action=block", "protocol=ipv6")
	rollbacks = append(rollbacks, func() {
		_, _ = runCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+fwRuleBlockIPv6)
	})

	// 4. Optional Kill Switch: allow gateway endpoint IP, block other non-loopback outbound.
	if killSwitch {
		_, _ = runCmd("netsh", "advfirewall", "firewall", "add", "rule",
			"name="+fwRuleAllowGW, "dir=out", "action=allow", "remoteip="+gatewayIP.String())
		_, _ = runCmd("netsh", "advfirewall", "firewall", "add", "rule",
			"name="+fwRuleKillOut, "dir=out", "action=block", "remoteip=any")
		rollbacks = append(rollbacks, func() {
			_, _ = runCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+fwRuleKillOut)
			_, _ = runCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+fwRuleAllowGW)
		})
	}

	return rollback, nil
}

func (b *WindowsBackend) VerifyEgress(ctx context.Context, expectedIP string) (string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, egressCheckURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("egress HTTP %d", resp.StatusCode)
	}
	var payload struct {
		IP string `json:"ip"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	if expectedIP != "" && payload.IP != expectedIP {
		return "", fmt.Errorf("egress mismatch: got %s expected %s", payload.IP, expectedIP)
	}
	if payload.IP == "" {
		return "", errors.New("empty egress ip")
	}
	return payload.IP, nil
}

func runCmd(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
