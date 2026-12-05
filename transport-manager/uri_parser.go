package transportmanager

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ParsedEndpoint describes the validated endpoint summary without leaking secrets.
type ParsedEndpoint struct {
	Protocol string
	Host     string
	Port     int
	Network  string
	Security string
	// SNI is the TLS/Reality server name the route presents; the hunter uses it
	// to make a real handshake when probing.
	SNI      string
	Label    string
	XrayJSON string
}

// ParseConfigToXrayJSON converts a vless://, trojan://, ss:// URI or raw Xray JSON
// into a complete Xray JSON configuration with a local SOCKS5 inbound on 127.0.0.1:10808.
func ParseConfigToXrayJSON(raw string) (*ParsedEndpoint, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty server config")
	}

	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("invalid xray JSON: %w", err)
		}
		return &ParsedEndpoint{
			Protocol: "xray-json",
			Host:     "custom",
			Port:     0,
			Network:  "custom",
			Security: "custom",
			Label:    "Custom Xray JSON",
			XrayJSON: trimmed,
		}, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid URI: %w", err)
	}

	switch strings.ToLower(u.Scheme) {
	case "vless":
		return buildVlessConfig(u)
	case "trojan":
		return buildTrojanConfig(u)
	case "ss":
		return buildShadowsocksConfig(u)
	default:
		return nil, fmt.Errorf("unsupported URI scheme %q (supported: vless://, trojan://, ss://, or Xray JSON)", u.Scheme)
	}
}

func baseXrayConfig(outbound map[string]any) (string, error) {
	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "warning",
		},
		"inbounds": []any{
			map[string]any{
				"tag":      "socks-in",
				"port":     10808,
				"listen":   "127.0.0.1",
				"protocol": "socks",
				"settings": map[string]any{
					"auth": "noauth",
					"udp":  true,
				},
				"sniffing": map[string]any{
					"enabled":      true,
					"destOverride": []string{"http", "tls", "quic"},
					"routeOnly":    true,
				},
			},
		},
		"outbounds": []any{
			outbound,
			map[string]any{
				"tag":      "direct",
				"protocol": "freedom",
			},
			map[string]any{
				"tag":      "block",
				"protocol": "blackhole",
			},
		},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{
					"type":        "field",
					"ip":          []string{"::/0"},
					"outboundTag": "block",
				},
				map[string]any{
					"type":        "field",
					"network":     "udp",
					"port":        "443",
					"domain":      []string{"domain:netflix.com", "domain:nflxvideo.net", "domain:disneyplus.com", "domain:hulu.com"},
					"outboundTag": "block",
				},
				map[string]any{
					"type": "field",
					"domain": []string{
						"regexp:.*\\.ru$",
						"regexp:.*\\.su$",
						"regexp:.*\\.xn--p1ai$",
					},
					"outboundTag": "direct",
				},
			},
		},
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// uriSNI returns the server name a share link asks for (sni=, or the older peer=).
func uriSNI(q url.Values) string {
	if sni := q.Get("sni"); sni != "" {
		return sni
	}
	return q.Get("peer")
}

func buildStreamSettings(q url.Values, defaultSecurity string) (map[string]any, string, string) {
	netType := q.Get("type")
	if netType == "" {
		netType = "tcp"
	}
	security := q.Get("security")
	if security == "" {
		security = defaultSecurity
	}

	stream := map[string]any{
		"network":  netType,
		"security": security,
	}

	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("peer")
	}
	fp := q.Get("fp")
	if fp == "" {
		fp = "chrome"
	}

	switch security {
	case "reality":
		stream["realitySettings"] = map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
			"publicKey":   q.Get("pbk"),
			"shortId":     q.Get("sid"),
			"spiderX":     q.Get("spx"),
		}
	case "tls":
		tlsCfg := map[string]any{
			"fingerprint": fp,
		}
		if sni != "" {
			tlsCfg["serverName"] = sni
		}
		if alpn := q.Get("alpn"); alpn != "" {
			tlsCfg["alpn"] = strings.Split(alpn, ",")
		}
		stream["tlsSettings"] = tlsCfg
	}

	switch netType {
	case "ws":
		path := q.Get("path")
		if path == "" {
			path = "/"
		}
		wsCfg := map[string]any{"path": path}
		if host := q.Get("host"); host != "" {
			wsCfg["headers"] = map[string]any{"Host": host}
		}
		stream["wsSettings"] = wsCfg
	case "grpc":
		stream["grpcSettings"] = map[string]any{
			"serviceName": q.Get("serviceName"),
		}
	case "xhttp":
		path := q.Get("path")
		if path == "" {
			path = "/"
		}
		xCfg := map[string]any{"path": path}
		if host := q.Get("host"); host != "" {
			xCfg["host"] = host
		}
		stream["xhttpSettings"] = xCfg
	}

	stream["sockopt"] = map[string]any{
		"tcpNoDelay":           true,
		"tcpKeepAliveInterval": 15,
		"tcpKeepAliveIdle":     30,
	}

	return stream, netType, security
}

func buildVlessConfig(u *url.URL) (*ParsedEndpoint, error) {
	uuid := u.User.Username()
	host := u.Hostname()
	portStr := u.Port()
	if uuid == "" || host == "" || portStr == "" {
		return nil, errors.New("vless:// URI must include uuid@host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid port %q", portStr)
	}

	q := u.Query()
	flow := q.Get("flow")
	encryption := q.Get("encryption")
	if encryption == "" {
		encryption = "none"
	}

	stream, netType, security := buildStreamSettings(q, "none")

	userObj := map[string]any{
		"id":         uuid,
		"encryption": encryption,
	}
	if flow != "" {
		userObj["flow"] = flow
	}

	outbound := map[string]any{
		"tag":      "proxy",
		"protocol": "vless",
		"settings": map[string]any{
			"vnext": []any{
				map[string]any{
					"address": host,
					"port":    port,
					"users":   []any{userObj},
				},
			},
		},
		"streamSettings": stream,
	}

	xrayJSON, err := baseXrayConfig(outbound)
	if err != nil {
		return nil, err
	}

	label := u.Fragment
	if label == "" {
		label = fmt.Sprintf("VLESS (%s)", host)
	}

	return &ParsedEndpoint{
		Protocol: "vless",
		Host:     host,
		Port:     port,
		Network:  netType,
		Security: security,
		SNI:      uriSNI(q),
		Label:    label,
		XrayJSON: xrayJSON,
	}, nil
}

func buildTrojanConfig(u *url.URL) (*ParsedEndpoint, error) {
	password := u.User.Username()
	host := u.Hostname()
	portStr := u.Port()
	if password == "" || host == "" || portStr == "" {
		return nil, errors.New("trojan:// URI must include password@host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid port %q", portStr)
	}

	stream, netType, security := buildStreamSettings(u.Query(), "tls")

	outbound := map[string]any{
		"tag":      "proxy",
		"protocol": "trojan",
		"settings": map[string]any{
			"servers": []any{
				map[string]any{
					"address":  host,
					"port":     port,
					"password": password,
				},
			},
		},
		"streamSettings": stream,
	}

	xrayJSON, err := baseXrayConfig(outbound)
	if err != nil {
		return nil, err
	}

	label := u.Fragment
	if label == "" {
		label = fmt.Sprintf("Trojan (%s)", host)
	}

	return &ParsedEndpoint{
		Protocol: "trojan",
		Host:     host,
		Port:     port,
		Network:  netType,
		Security: security,
		SNI:      uriSNI(u.Query()),
		Label:    label,
		XrayJSON: xrayJSON,
	}, nil
}

func buildShadowsocksConfig(u *url.URL) (*ParsedEndpoint, error) {
	host := u.Hostname()
	portStr := u.Port()
	if host == "" || portStr == "" {
		return nil, errors.New("ss:// URI must include host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid port %q", portStr)
	}

	userInfo := u.User.String()
	method := ""
	password := ""
	if strings.Contains(userInfo, ":") {
		parts := strings.SplitN(userInfo, ":", 2)
		method, password = parts[0], parts[1]
	} else if userInfo != "" {
		decoded, decErr := base64.RawURLEncoding.DecodeString(userInfo)
		if decErr != nil {
			decoded, decErr = base64.StdEncoding.DecodeString(userInfo)
		}
		if decErr == nil && strings.Contains(string(decoded), ":") {
			parts := strings.SplitN(string(decoded), ":", 2)
			method, password = parts[0], parts[1]
		}
	}
	if method == "" || password == "" {
		return nil, errors.New("ss:// URI missing method:password")
	}

	outbound := map[string]any{
		"tag":      "proxy",
		"protocol": "shadowsocks",
		"settings": map[string]any{
			"servers": []any{
				map[string]any{
					"address":  host,
					"port":     port,
					"method":   method,
					"password": password,
				},
			},
		},
	}

	xrayJSON, err := baseXrayConfig(outbound)
	if err != nil {
		return nil, err
	}

	label := u.Fragment
	if label == "" {
		label = fmt.Sprintf("Shadowsocks (%s)", host)
	}

	return &ParsedEndpoint{
		Protocol: "shadowsocks",
		Host:     host,
		Port:     port,
		Network:  "tcp",
		Security: method,
		Label:    label,
		XrayJSON: xrayJSON,
	}, nil
}
