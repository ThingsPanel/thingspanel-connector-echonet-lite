package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

func Schema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"host"}, "properties": map[string]any{
		"host":         map[string]any{"type": "string", "title": "设备局域网 IP", "description": "填写已授权的设备地址（IPv4 或 IPv6，可含 zone）；空调请使用可信局域网。"},
		"device_class": map[string]any{"type": "string", "title": "设备类型", "enum": []string{"meter", "home_air_conditioner"}, "default": "meter", "enumNames": []string{"低压智能电表", "家庭空调（ECHONET Lite）"}},
		"name":         map[string]any{"type": "string", "title": "设备名称"},
		"instance":     map[string]any{"type": "integer", "title": "设备实例号（通常为 1）", "minimum": 1, "maximum": 127, "default": 1},
	}}
}

var controller = [3]byte{5, 255, 1}
var port = 3610 // UDP request and response destination port per specification. Test uses a fixture port override.
var listenPort = 3610
var receiveSlot = make(chan struct{}, 1)

func objectAddress(cfg map[string]any) (string, [3]byte, error) {
	host := value(cfg, "host")
	ipText := host
	if zone := strings.LastIndex(host, "%"); zone >= 0 {
		ipText = host[:zone]
	}
	if ip := net.ParseIP(ipText); ip == nil || ip.Equal(net.IPv4bcast) {
		return "", [3]byte{}, fmt.Errorf("literal unicast IP required")
	}
	a, e := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if e != nil || a.IP == nil || a.IP.IsUnspecified() || a.IP.IsMulticast() || host == "" {
		return "", [3]byte{}, fmt.Errorf("authorized unicast meter IP required")
	}
	i := 1
	if v, exists := cfg["instance"]; exists {
		switch x := v.(type) {
		case int:
			i = x
		case float64:
			if x != float64(int(x)) {
				return "", [3]byte{}, fmt.Errorf("integer instance required")
			}
			i = int(x)
		default:
			return "", [3]byte{}, fmt.Errorf("integer instance required")
		}
	}
	if i < 1 || i > 127 {
		return "", [3]byte{}, fmt.Errorf("instance must be 1..127")
	}
	switch value(cfg, "device_class") {
	case "", "meter":
		return a.String(), [3]byte{2, 0x88, byte(i)}, nil
	case "home_air_conditioner":
		// Vendor requires a secure local network. Avoid public IP requests;
		// link-local, private networks and local lab fixture only.
		if !a.IP.IsPrivate() && !a.IP.IsLinkLocalUnicast() && !a.IP.IsLoopback() {
			return "", [3]byte{}, fmt.Errorf("air conditioner requires an authorized private or link-local IP")
		}
		return a.String(), [3]byte{1, 0x30, byte(i)}, nil
	default:
		return "", [3]byte{}, fmt.Errorf("unsupported ECHONET device class")
	}
}
func getRequest(tid [2]byte, eoj [3]byte, prop byte) []byte {
	return []byte{0x10, 0x81, tid[0], tid[1], controller[0], controller[1], controller[2], eoj[0], eoj[1], eoj[2], 0x62, 1, prop, 0}
}
func parseProperty(b []byte, tid [2]byte, eoj [3]byte, prop byte) ([]byte, error) {
	if len(b) < 14 || b[0] != 0x10 || b[1] != 0x81 || b[2] != tid[0] || b[3] != tid[1] || string(b[4:7]) != string(eoj[:]) || string(b[7:10]) != string(controller[:]) || b[10] != 0x72 || b[11] != 1 || b[12] != prop || b[13] == 0 || len(b) != 14+int(b[13]) {
		return nil, fmt.Errorf("unmatched, malformed or rejected ECHONET Lite response")
	}
	return b[14:], nil
}

// Requests one read-only EPC at a time; serial polling prevents simultaneous bind of local UDP/3610.
func readPower(ctx context.Context, cfg map[string]any) (map[string]any, error) {
	select {
	case receiveSlot <- struct{}{}:
		defer func() { <-receiveSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	addr, eoj, e := objectAddress(cfg)
	if e != nil {
		return nil, e
	}
	remote, e := net.ResolveUDPAddr("udp", addr)
	if e != nil {
		return nil, fmt.Errorf("invalid meter address")
	}
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	conn, e := net.ListenUDP(network, &net.UDPAddr{Port: listenPort})
	if e != nil {
		return nil, fmt.Errorf("bind UDP receive port failed: %w", e)
	}
	defer conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var tid [2]byte
	if _, e := rand.Read(tid[:]); e != nil {
		return nil, e
	}
	if _, e := conn.WriteToUDP(getRequest(tid, eoj, 0xe7), remote); e != nil {
		return nil, fmt.Errorf("ECHONET request failed")
	}
	buf := make([]byte, 2048)
	for {
		n, from, e := conn.ReadFromUDP(buf)
		if e != nil {
			return nil, fmt.Errorf("ECHONET response unavailable")
		}
		if !from.IP.Equal(remote.IP) || (remote.Zone != "" && from.Zone != remote.Zone) {
			continue
		}
		if n < 4 || buf[2] != tid[0] || buf[3] != tid[1] {
			continue
		}
		edt, e := parseProperty(buf[:n], tid, eoj, 0xe7)
		if e != nil {
			return nil, e
		}
		if len(edt) != 4 {
			return nil, fmt.Errorf("E7 expected signed 4-byte W")
		}
		v := int32(binary.BigEndian.Uint32(edt))
		if v < -2147483647 || v > 2147483645 {
			return nil, fmt.Errorf("E7 power unavailable/out of range")
		}
		return map[string]any{"instantaneous_power_w": v, "observed_at": time.Now().UTC().Format(time.RFC3339)}, nil
	}
}
func Discover(ctx context.Context, cfg map[string]any) ([]Device, error) {
	if value(cfg, "device_class") == "home_air_conditioner" {
		if _, e := readAC(ctx, cfg); e != nil {
			return nil, e
		}
		n := value(cfg, "name")
		if n == "" {
			n = "ECHONET Lite home air conditioner"
		}
		return []Device{{ID: "air-conditioner", Name: n, Description: "Configured local home air conditioner EOJ 0130; verified standard properties"}}, nil
	}
	if _, e := readPower(ctx, cfg); e != nil {
		return nil, e
	}
	n := value(cfg, "name")
	if n == "" {
		n = "ECHONET Lite smart meter"
	}
	return []Device{{ID: "meter", Name: n, Description: "Configured low-voltage meter EOJ 0288, E7 only"}}, nil
}
func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	if value(cfg, "device_class") == "home_air_conditioner" {
		m, err := readAC(ctx, cfg)
		if err != nil {
			return nil, err
		}
		return map[string]map[string]any{"air-conditioner": m}, nil
	}
	m, e := readPower(ctx, cfg)
	if e != nil {
		return nil, e
	}
	return map[string]map[string]any{"meter": m}, nil
}
