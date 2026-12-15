package transportmanager

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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

// SplitRoutingOptions controls Xray destination routing for traffic that entered the TUN.
type SplitRoutingOptions struct {
	BypassRuDomains   bool
	EnabledCategories []string
	CustomDomains     []string
}

var categoryDomains = map[string][]string{
	"banks": {
		"domain:sberbank.ru",
		"domain:online.sberbank.ru",
		"domain:tinkoff.ru",
		"domain:tbank.ru",
		"domain:vtb.ru",
		"domain:alfabank.ru",
		"domain:raiffeisen.ru",
		"domain:gazprombank.ru",
		"domain:yoomoney.ru",
		"domain:ozon.ru",
	},
	"gov": {
		"domain:gosuslugi.ru",
		"domain:esia.gosuslugi.ru",
		"domain:nalog.gov.ru",
		"domain:mos.ru",
		"domain:gov.ru",
	},
	"maps": {
		"domain:yandex.ru",
		"domain:maps.yandex.ru",
		"domain:2gis.ru",
	},
	"taxi": {
		"domain:taxi.yandex.ru",
		"domain:go.yandex",
		"domain:city-mobil.ru",
	},
}

// BuildSplitRoutingRules returns explicit Xray routing rules for TUN traffic.
func BuildSplitRoutingRules(opts SplitRoutingOptions) []any {
	rules := []any{
		map[string]any{
			"type":        "field",
			"ip":          []string{"::/0"},
			"outboundTag": "block",
		},
		map[string]any{
			"type":        "field",
			"inboundTag":  []string{"socks-in"},
			"port":        "53",
			"outboundTag": "dns-out",
		},
		map[string]any{
			"type":        "field",
			"network":     "udp",
			"port":        "443",
			"outboundTag": "block",
		},
		map[string]any{
			"type": "field",
			"ip": []string{
				"10.0.0.0/8",
				"172.16.0.0/12",
				"192.168.0.0/16",
				"127.0.0.0/8",
				"169.254.0.0/16",
				"100.64.0.0/10",
			},
			"outboundTag": "direct",
		},
	}

	var directDomains []string
	for _, d := range opts.CustomDomains {
		d = strings.TrimSpace(d)
		if d != "" {
			directDomains = append(directDomains, "domain:"+d)
		}
	}
	for _, cat := range opts.EnabledCategories {
		if list, ok := categoryDomains[strings.ToLower(strings.TrimSpace(cat))]; ok {
			directDomains = append(directDomains, list...)
		}
	}
	if opts.BypassRuDomains {
		directDomains = append(directDomains,
			`regexp:.*\.ru$`,
			`regexp:.*\.su$`,
			`regexp:.*\.xn--p1ai$`,
		)
	}
	if len(directDomains) > 0 {
		rules = append(rules, map[string]any{
			"type":        "field",
			"domain":      directDomains,
			"outboundTag": "direct",
		})
	}
	return rules
}

func extractOutboundHost(outbound map[string]any) string {
	settings, ok := outbound["settings"].(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"vnext", "servers"} {
		list, ok := settings[key].([]any)
		if !ok || len(list) == 0 {
			continue
		}
		if first, ok := list[0].(map[string]any); ok {
			if addr, ok := first["address"].(string); ok {
				return strings.TrimSpace(addr)
			}
		}
	}
	return ""
}

func baseXrayConfig(outbound map[string]any) (string, error) {
	if outbound != nil {
		if _, ok := outbound["domainStrategy"]; !ok {
			outbound["domainStrategy"] = "UseIPv4"
		}
	}
	dnsServers := []any{}
	if host := extractOutboundHost(outbound); host != "" && net.ParseIP(host) == nil {
		// Resolve the proxy server's own hostname directly via the OS resolver
		// so Xray never loops its outbound dial through the proxy DNS path.
		dnsServers = append(dnsServers, map[string]any{
			"address": "localhost",
			"domains": []string{"full:" + host},
		})
	}
	dnsServers = append(dnsServers, "tcp://1.1.1.1", "tcp://8.8.8.8")

	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "info",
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
		"dns": map[string]any{
			"servers":       dnsServers,
			"queryStrategy": "UseIPv4",
		},
		"outbounds": []any{
			outbound,
			map[string]any{
				"tag":      "dns-out",
				"protocol": "dns",
			},
			map[string]any{
				"tag":      "direct",
				"protocol": "freedom",
				"settings": map[string]any{
					"domainStrategy": "UseIPv4",
				},
			},
			map[string]any{
				"tag":      "block",
				"protocol": "blackhole",
			},
		},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": BuildSplitRoutingRules(SplitRoutingOptions{
				BypassRuDomains: true,
			}),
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
		if mode := q.Get("mode"); mode != "" {
			xCfg["mode"] = mode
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
