package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultEnvFile    = "/etc/neverdark/node-sync.env"
	defaultXrayConfig = "/usr/local/etc/xray/config.json"
	defaultReloadCmd  = "systemctl reload xray"
)

type config struct {
	NodeID           string
	ControlPlaneURL  string
	NodeSecret       string
	XrayConfigPath   string
	LegacySharedUUID string
	ReloadCmd        string
	HTTPClient       *http.Client
	ReloadFn         func(ctx context.Context, configPath string) error
}

// loadEnvFile loads KEY=VALUE entries from path without overriding existing env vars.
// Missing env files are ignored when optional is true.
func loadEnvFile(path string, optional bool) error {
	f, err := os.Open(path)
	if err != nil {
		if optional && os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k == "" {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
	return sc.Err()
}

func configFromEnv() (config, error) {
	cfg := config{
		NodeID:           strings.TrimSpace(os.Getenv("NODE_ID")),
		ControlPlaneURL:  strings.TrimSpace(os.Getenv("CONTROL_PLANE_URL")),
		NodeSecret:       strings.TrimSpace(os.Getenv("NODE_SYNC_SECRET")),
		XrayConfigPath:   strings.TrimSpace(os.Getenv("XRAY_CONFIG_PATH")),
		LegacySharedUUID: strings.TrimSpace(os.Getenv("LEGACY_SHARED_UUID")),
		ReloadCmd:        strings.TrimSpace(os.Getenv("XRAY_RELOAD_CMD")),
		HTTPClient:       &http.Client{Timeout: 15 * time.Second},
	}
	if cfg.XrayConfigPath == "" {
		cfg.XrayConfigPath = defaultXrayConfig
	}
	if cfg.ReloadCmd == "" {
		cfg.ReloadCmd = defaultReloadCmd
	}
	if cfg.NodeID == "" {
		return cfg, errors.New("NODE_ID is required")
	}
	if cfg.ControlPlaneURL == "" {
		return cfg, errors.New("CONTROL_PLANE_URL is required")
	}
	if cfg.NodeSecret == "" {
		return cfg, errors.New("NODE_SYNC_SECRET is required")
	}
	cfg.ReloadFn = func(ctx context.Context, _ string) error {
		parts := strings.Fields(cfg.ReloadCmd)
		if len(parts) == 0 {
			return errors.New("XRAY_RELOAD_CMD is empty")
		}
		cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("reload failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return cfg, nil
}

func clientListVersion(uuids []string) string {
	sorted := make([]string, len(uuids))
	copy(sorted, uuids)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])[:16]
}

func reconcileXrayClientsConfig(rawConfig []byte, activeUUIDs []string, legacySharedUUID string) ([]byte, bool, error) {
	var parsed map[string]any
	if err := json.Unmarshal(rawConfig, &parsed); err != nil {
		return nil, false, fmt.Errorf("parse xray config: %w", err)
	}
	inbounds, ok := parsed["inbounds"].([]any)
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
	out, err := json.MarshalIndent(parsed, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func writeFileAtomicWithBackup(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if prev, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".bak", prev, 0o600); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".nd-sync-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func postAck(ctx context.Context, client *http.Client, base, secret, nodeID, version string, count int, ok bool, errMsg string) {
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
		log.Printf("node-sync ack failed: %v", err)
		return
	}
	_ = resp.Body.Close()
}

func runSync(ctx context.Context, cfg config) (version string, changed bool, clientCount int, err error) {
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	base := strings.TrimRight(cfg.ControlPlaneURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/node/clients", nil)
	if err != nil {
		return "", false, 0, err
	}
	req.Header.Set("X-Node-Secret", cfg.NodeSecret)
	resp, err := client.Do(req)
	if err != nil {
		return "", false, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, 0, fmt.Errorf("control plane HTTP %d", resp.StatusCode)
	}
	var payload struct {
		UUIDs []string `json:"uuids"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return "", false, 0, fmt.Errorf("decode clients response: %w", err)
	}
	version = clientListVersion(payload.UUIDs)
	clientCount = len(payload.UUIDs)

	raw, err := os.ReadFile(cfg.XrayConfigPath)
	if err != nil {
		postAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, clientCount, false, err.Error())
		return version, false, clientCount, err
	}
	updated, changed, err := reconcileXrayClientsConfig(raw, payload.UUIDs, cfg.LegacySharedUUID)
	if err != nil {
		postAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, clientCount, false, err.Error())
		return version, false, clientCount, err
	}
	if changed {
		if err := writeFileAtomicWithBackup(cfg.XrayConfigPath, updated); err != nil {
			postAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, clientCount, false, err.Error())
			return version, false, clientCount, err
		}
		if cfg.ReloadFn != nil {
			if err := cfg.ReloadFn(ctx, cfg.XrayConfigPath); err != nil {
				if bak, berr := os.ReadFile(cfg.XrayConfigPath + ".bak"); berr == nil {
					_ = writeFileAtomicWithBackup(cfg.XrayConfigPath, bak)
				}
				postAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, clientCount, false, err.Error())
				return version, true, clientCount, err
			}
		}
	}
	postAck(ctx, client, base, cfg.NodeSecret, cfg.NodeID, version, clientCount, true, "")
	return version, changed, clientCount, nil
}

func main() {
	envPath := flag.String("env", "", "Path to node-sync env file (default: /etc/neverdark/node-sync.env)")
	flag.Parse()

	path := strings.TrimSpace(*envPath)
	optional := false
	if path == "" {
		if v := strings.TrimSpace(os.Getenv("NODE_SYNC_ENV_FILE")); v != "" {
			path = v
		} else {
			path = defaultEnvFile
			optional = true
		}
	}
	if err := loadEnvFile(path, optional); err != nil {
		log.Fatalf("neverdark-node-sync: load env %s: %v", path, err)
	}
	cfg, err := configFromEnv()
	if err != nil {
		log.Fatalf("neverdark-node-sync: invalid config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	version, changed, count, err := runSync(ctx, cfg)
	if err != nil {
		log.Printf("neverdark-node-sync FAILED (node=%s version=%s clients=%d): %v", cfg.NodeID, version, count, err)
		os.Exit(1)
	}
	log.Printf("neverdark-node-sync OK (node=%s version=%s clients=%d changed=%v)", cfg.NodeID, version, count, changed)
}
