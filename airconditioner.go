package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"time"
)

var acProperties = []byte{0x80, 0xB0, 0xB3, 0xBB}

func batchGet(tid [2]byte, eoj [3]byte, props []byte) []byte {
	b := []byte{0x10, 0x81, tid[0], tid[1], controller[0], controller[1], controller[2], eoj[0], eoj[1], eoj[2], 0x62, byte(len(props))}
	for _, p := range props {
		b = append(b, p, 0)
	}
	return b
}
func parseACResponse(b []byte, tid [2]byte, eoj [3]byte) (map[string]any, error) {
	if len(b) < 12 || b[0] != 0x10 || b[1] != 0x81 || b[2] != tid[0] || b[3] != tid[1] || string(b[4:7]) != string(eoj[:]) || string(b[7:10]) != string(controller[:]) || b[10] != 0x72 || int(b[11]) != len(acProperties) {
		return nil, fmt.Errorf("invalid air conditioner response")
	}
	m := map[string]any{}
	seen := map[byte]bool{}
	at := 12
	for i := 0; i < int(b[11]); i++ {
		if len(b) < at+3 || b[at+1] != 1 || seen[b[at]] {
			return nil, fmt.Errorf("malformed or duplicate HVAC property")
		}
		prop, v := b[at], b[at+2]
		seen[prop] = true
		at += 3
		switch prop {
		case 0x80:
			if v == 0x30 {
				m["power_on"] = true
			} else if v == 0x31 {
				m["power_on"] = false
			} else {
				return nil, fmt.Errorf("unknown operation status")
			}
		case 0xB0:
			switch v {
			case 0x41:
				m["mode"] = "auto"
			case 0x42:
				m["mode"] = "cool"
			case 0x43:
				m["mode"] = "heat"
			case 0x44:
				m["mode"] = "dry"
			case 0x45:
				m["mode"] = "fan"
			case 0x40:
				m["mode"] = "other"
			default:
				return nil, fmt.Errorf("unknown operation mode")
			}
		case 0xB3:
			if v <= 50 {
				m["target_temperature_c"] = int(v)
			} // spec 0..50, no write range claimed
		case 0xBB:
			if v != 0x7E && v != 0x7F && v != 0x80 {
				m["room_temperature_c"] = int(int8(v))
			}
		default:
			return nil, fmt.Errorf("unexpected HVAC property")
		}
	}
	if at != len(b) || len(seen) != len(acProperties) {
		return nil, fmt.Errorf("trailing or missing HVAC properties")
	}
	m["observed_at"] = time.Now().UTC().Format(time.RFC3339)
	return m, nil
}
func readAC(ctx context.Context, cfg map[string]any) (map[string]any, error) {
	select {
	case receiveSlot <- struct{}{}:
		defer func() { <-receiveSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	addr, eoj, err := objectAddress(cfg)
	if err != nil {
		return nil, err
	}
	if eoj[0] != 1 || eoj[1] != 0x30 {
		return nil, fmt.Errorf("wrong class")
	}
	remote, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	c, err := net.ListenUDP(network, &net.UDPAddr{Port: listenPort})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	deadline := time.Now().Add(5 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	_ = c.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	var tid [2]byte
	if _, err := rand.Read(tid[:]); err != nil {
		return nil, err
	}
	if _, err := c.WriteToUDP(batchGet(tid, eoj, acProperties), remote); err != nil {
		return nil, err
	}
	buf := make([]byte, 512)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return nil, fmt.Errorf("HVAC response unavailable")
		}
		if !from.IP.Equal(remote.IP) || from.Port != remote.Port || (remote.Zone != "" && remote.Zone != from.Zone) || n < 4 || buf[2] != tid[0] || buf[3] != tid[1] {
			continue
		}
		return parseACResponse(buf[:n], tid, eoj)
	}
}
