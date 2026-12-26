package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// NodeSyncStatus records the last apply result reported by one Xray exit node.
type NodeSyncStatus struct {
	NodeID      string    `json:"nodeId"`
	Version     string    `json:"version"`
	ClientCount int       `json:"clientCount"`
	OK          bool      `json:"ok"`
	LastError   string    `json:"lastError,omitempty"`
	AppliedAt   time.Time `json:"appliedAt"`
}

type nodeSyncRegistry struct {
	mu    sync.Mutex
	nodes map[string]NodeSyncStatus
}

var globalNodeSync = &nodeSyncRegistry{
	nodes: make(map[string]NodeSyncStatus),
}

func (r *nodeSyncRegistry) record(st NodeSyncStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nodes == nil {
		r.nodes = make(map[string]NodeSyncStatus)
	}
	r.nodes[st.NodeID] = st
}

func (r *nodeSyncRegistry) snapshot() map[string]NodeSyncStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]NodeSyncStatus, len(r.nodes))
	for k, v := range r.nodes {
		out[k] = v
	}
	return out
}

// clientListVersion computes a deterministic short SHA-256 digest of a sorted
// UUID list so nodes and the control plane can verify exact convergence.
func clientListVersion(uuids []string) string {
	sorted := make([]string, len(uuids))
	copy(sorted, uuids)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])[:16]
}

// RevokeAccountAccess marks an account revoked and persists atomically so
// ActiveSubUUIDs / GET /v1/node/clients immediately excludes its UUID while
// preserving historical expiry metadata for audit.
func (s *Store) RevokeAccountAccess(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("account key required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[key]
	if !ok {
		return errors.New("account key not found")
	}
	prev := *acc
	acc.Revoked = true
	if err := s.persistStateLocked(); err != nil {
		*acc = prev
		return err
	}
	return nil
}

func (s *Server) checkNodeSecret(r *http.Request) bool {
	secret := os.Getenv("NODE_SYNC_SECRET")
	got := r.Header.Get("X-Node-Secret")
	return secret != "" && subtle.ConstantTimeCompare([]byte(secret), []byte(got)) == 1
}

func (s *Server) handleNodeClientsAck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.checkNodeSecret(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	var in struct {
		NodeID      string `json:"nodeId"`
		Version     string `json:"version"`
		ClientCount int    `json:"clientCount"`
		OK          bool   `json:"ok"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "nodeId required"})
		return
	}
	st := NodeSyncStatus{
		NodeID:      nodeID,
		Version:     strings.TrimSpace(in.Version),
		ClientCount: in.ClientCount,
		OK:          in.OK,
		LastError:   strings.TrimSpace(in.Error),
		AppliedAt:   time.Now().UTC(),
	}
	globalNodeSync.record(st)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": st})
}

func (s *Server) handleAdminNodeSyncStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	got := strings.TrimSpace(r.Header.Get("X-Admin-Secret"))
	if s.adminSecret == "" || subtle.ConstantTimeCompare([]byte(s.adminSecret), []byte(got)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	active := s.store.ActiveSubUUIDs(time.Now().UTC())
	wantVer := clientListVersion(active)
	nodes := globalNodeSync.snapshot()
	converged := len(nodes) > 0
	for _, st := range nodes {
		if !st.OK || st.Version != wantVer {
			converged = false
			break
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     wantVer,
		"activeCount": len(active),
		"converged":   converged,
		"nodes":       nodes,
	})
}

// reconcileXrayClientsConfig updates every vless inbound's settings.clients
// deterministically to match activeUUIDs (plus legacySharedUUID when non-empty
// so existing shared-key clients are not cut off during migration).
// Preserves each inbound's flow setting (e.g. xtls-rprx-vision on r1-reality).
func reconcileXrayClientsConfig(rawConfig []byte, activeUUIDs []string, legacySharedUUID string) ([]byte, bool, error) {
	var cfg map[string]any
	if err := json.Unmarshal(rawConfig, &cfg); err != nil {
		return nil, false, fmt.Errorf("parse xray config: %w", err)
	}
	inbounds, ok := cfg["inbounds"].([]any)
	if !ok {
		return nil, false, errors.New("xray config missing inbounds array")
	}

	seen := make(map[string]struct{}, len(activeUUIDs)+1)
	desired := make([]string, 0, len(activeUUIDs)+1)
	for _, u := range activeUUIDs {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if _, dup := seen[u]; !dup {
			seen[u] = struct{}{}
			desired = append(desired, u)
		}
	}
	if leg := strings.TrimSpace(legacySharedUUID); leg != "" {
		if _, dup := seen[leg]; !dup {
			seen[leg] = struct{}{}
			desired = append(desired, leg)
		}
	}
	sort.Strings(desired)

	changed := false
	for _, item := range inbounds {
		ib, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if proto, _ := ib["protocol"].(string); !strings.EqualFold(proto, "vless") {
			continue
		}
		settings, ok := ib["settings"].(map[string]any)
		if !ok {
			continue
		}
		// Infer flow from existing client entry or network (tcp+reality uses vision).
		flow := ""
		existingIDs := make([]string, 0)
		if curClients, ok := settings["clients"].([]any); ok {
			for _, c := range curClients {
				cm, ok := c.(map[string]any)
				if !ok {
					continue
				}
				if id, _ := cm["id"].(string); id != "" {
					existingIDs = append(existingIDs, id)
				}
				if flow == "" {
					if f, _ := cm["flow"].(string); f != "" {
						flow = f
					}
				}
			}
		}
		sort.Strings(existingIDs)
		if strings.Join(existingIDs, "\n") == strings.Join(desired, "\n") {
			continue
		}
		newClients := make([]map[string]any, 0, len(desired))
		for _, id := range desired {
			entry := map[string]any{"id": id}
			if flow != "" {
				entry["flow"] = flow
			}
			newClients = append(newClients, entry)
		}
		settings["clients"] = newClients
		changed = true
	}

	if !changed {
		return rawConfig, false, nil
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

type nodeSyncConfig struct {
	NodeID           string
	ControlPlaneURL  string
	NodeSecret       string
	XrayConfigPath   string
	LegacySharedUUID string
	HTTPClient       *http.Client
	ReloadFn         func(configPath string) error
}

// syncNodeOnce pulls authoritative active UUIDs from GET /v1/node/clients,
// atomically updates the local Xray config if changed, calls ReloadFn to apply
// it, and reports the actual result to POST /v1/node/clients/ack.
func syncNodeOnce(ctx context.Context, cfg nodeSyncConfig) (version string, changed bool, err error) {
	if cfg.NodeID == "" || cfg.ControlPlaneURL == "" || cfg.NodeSecret == "" || cfg.XrayConfigPath == "" {
		return "", false, errors.New("incomplete node sync config")
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	base := strings.TrimRight(cfg.ControlPlaneURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/node/clients", nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("X-Node-Secret", cfg.NodeSecret)
	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("node clients HTTP %d", resp.StatusCode)
	}
	var payload struct {
		UUIDs []string `json:"uuids"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return "", false, err
	}
	version = clientListVersion(payload.UUIDs)

	raw, err := os.ReadFile(cfg.XrayConfigPath)
	if err != nil {
		postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), false, err.Error())
		return version, false, err
	}
	updated, changed, err := reconcileXrayClientsConfig(raw, payload.UUIDs, cfg.LegacySharedUUID)
	if err != nil {
		postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), false, err.Error())
		return version, false, err
	}
	if changed {
		if err := os.MkdirAll(filepath.Dir(cfg.XrayConfigPath), 0o755); err != nil {
			postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), false, err.Error())
			return version, false, err
		}
		if err := writeFileAtomicWithBackup(cfg.XrayConfigPath, updated); err != nil {
			postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), false, err.Error())
			return version, false, err
		}
		if cfg.ReloadFn != nil {
			if err := cfg.ReloadFn(cfg.XrayConfigPath); err != nil {
				// Restore backup so node does not stay on an unverified config.
				if bak, berr := os.ReadFile(cfg.XrayConfigPath + ".bak"); berr == nil {
					_ = os.WriteFile(cfg.XrayConfigPath, bak, 0o600)
				}
				postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), false, err.Error())
				return version, true, err
			}
		}
	}
	postNodeAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, len(payload.UUIDs), true, "")
	return version, changed, nil
}

func postNodeAck(ctx context.Context, client *http.Client, base, secret, nodeID, version string, count int, ok bool, errMsg string) {
	body, err := json.Marshal(map[string]any{
		"nodeId":      nodeID,
		"version":     version,
		"clientCount": count,
		"ok":          ok,
		"error":       errMsg,
	})
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/node/clients/ack", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Node-Secret", secret)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}
