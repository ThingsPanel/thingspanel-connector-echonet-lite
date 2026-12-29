package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"time"
)

// Protocol-level transport only. No MQTT or HTTP command entrypoint is registered.
// A platform-scoped durable execution claim and current device binding must precede any call.
// Setpoint bounds are model-specific and are deliberately not guessed.
type acControl struct {
	property, value  byte
	minimum, maximum int
}

func acPower(on bool) acControl {
	if on {
		return acControl{property: 0x80, value: 0x30}
	}
	return acControl{property: 0x80, value: 0x31}
}

// A restricted user/operator-approved setpoint interval, taken from the exact installed indoor unit.
// The protocol's 0–50 range is not a manufacturer's recommended operating interval.
func acSetpoint(c, min, max int) (acControl, error) {
	if min < 0 || max > 50 || min >= max || c < min || c > max {
		return acControl{}, fmt.Errorf("setpoint outside verified model interval")
	}
	return acControl{property: 0xB3, value: byte(c), minimum: min, maximum: max}, nil
}
func acMode(mode string) (acControl, error) {
	v, ok := map[string]byte{"auto": 0x41, "cool": 0x42, "heat": 0x43, "dry": 0x44, "fan": 0x45}[mode]
	if !ok {
		return acControl{}, fmt.Errorf("unsupported mode")
	}
	return acControl{property: 0xB0, value: v}, nil
}

// Decode standard EPC property map: enumeration for 0..15 entries, else 16 octets
// indexed by low nibble, bit index = high nibble minus 8.
func acPropertyMap(b []byte) (map[byte]bool, error) {
	if len(b) == 0 {
		return nil, fmt.Errorf("empty property map")
	}
	m := map[byte]bool{}
	n := int(b[0])
	if n < 16 {
		if len(b) != n+1 {
			return nil, fmt.Errorf("bad enumeration size")
		}
		for _, p := range b[1:] {
			if p < 0x80 || m[p] {
				return nil, fmt.Errorf("bad enumeration")
			}
			m[p] = true
		}
	} else {
		if len(b) != 17 || n > 128 {
			return nil, fmt.Errorf("bad bitmap")
		}
		for j, v := range b[1:] {
			for bit := 0; bit < 8; bit++ {
				if v&(1<<bit) != 0 {
					m[byte((8+bit)<<4|j)] = true
				}
			}
		}
		if len(m) != n {
			return nil, fmt.Errorf("bad bitmap cardinality")
		}
	}
	return m, nil
}
func acSetC(tid [2]byte, eoj [3]byte, c acControl) []byte {
	return []byte{0x10, 0x81, tid[0], tid[1], controller[0], controller[1], controller[2], eoj[0], eoj[1], eoj[2], 0x61, 1, c.property, 1, c.value}
}
func acSetResponse(b []byte, tid [2]byte, eoj [3]byte, p byte) error {
	if len(b) != 14 || b[0] != 0x10 || b[1] != 0x81 || b[2] != tid[0] || b[3] != tid[1] || string(b[4:7]) != string(eoj[:]) || string(b[7:10]) != string(controller[:]) || b[10] != 0x71 || b[11] != 1 || b[12] != p || b[13] != 0 {
		return fmt.Errorf("SetC response rejected or malformed")
	}
	return nil
}

// Single bounded transaction sequence: advertised read & write capability,
// then SetC exactly once, then independent fresh GET with exact state readback.
// A transport failure after sending SetC is uncertain, never an automatic retry.
func setACAndReadback(ctx context.Context, cfg map[string]any, command acControl, authorize func(context.Context) bool) error {
	if value(cfg, "device_class") != "home_air_conditioner" {
		return fmt.Errorf("wrong device class")
	}
	switch command.property {
	case 0x80:
		if command.value != 0x30 && command.value != 0x31 {
			return fmt.Errorf("invalid power")
		}
	case 0xB0:
		if command.value < 0x41 || command.value > 0x45 {
			return fmt.Errorf("invalid mode")
		}
	case 0xB3:
		if command.minimum < 0 || command.maximum > 50 || command.minimum >= command.maximum || int(command.value) < command.minimum || int(command.value) > command.maximum {
			return fmt.Errorf("invalid setpoint")
		}
	default:
		return fmt.Errorf("unsupported control")
	}
	select {
	case receiveSlot <- struct{}{}:
		defer func() { <-receiveSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}
	addr, eoj, e := objectAddress(cfg)
	if e != nil {
		return e
	}
	remote, e := net.ResolveUDPAddr("udp", addr)
	if e != nil {
		return e
	}
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	c, e := net.ListenUDP(network, &net.UDPAddr{Port: listenPort})
	if e != nil {
		return e
	}
	defer c.Close()
	deadline := time.Now().Add(5 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	_ = c.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	used := map[[2]byte]bool{}
	exchange := func(makeReq func([2]byte) []byte) ([]byte, [2]byte, error) {
		var tid [2]byte
		for {
			if _, err := rand.Read(tid[:]); err != nil {
				return nil, tid, err
			}
			if !used[tid] {
				used[tid] = true
				break
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, tid, err
		}
		if _, err := c.WriteToUDP(makeReq(tid), remote); err != nil {
			return nil, tid, err
		}
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return nil, tid, err
			}
			if !from.IP.Equal(remote.IP) || from.Port != remote.Port || (remote.Zone != "" && remote.Zone != from.Zone) || n < 4 || buf[2] != tid[0] || buf[3] != tid[1] {
				continue
			}
			return buf[:n], tid, nil
		}
	}
	get := func(p byte) ([]byte, error) {
		b, tid, err := exchange(func(t [2]byte) []byte { return getRequest(t, eoj, p) })
		if err != nil {
			return nil, err
		}
		return parseProperty(b, tid, eoj, p)
	}
	for _, epc := range []byte{0x9F, 0x9E} {
		raw, err := get(epc)
		if err != nil {
			return fmt.Errorf("device capability unavailable: %w", err)
		}
		m, err := acPropertyMap(raw)
		if err != nil || !m[command.property] {
			return fmt.Errorf("requested control not advertised")
		}
	}
	// Even the model-configured setpoint cannot be emitted by the application
	// unless this operation is behind the owner gate. The helper is not registered.
	if authorize == nil || ctx.Err() != nil || !authorize(ctx) || ctx.Err() != nil {
		return fmt.Errorf("current command authority not verified")
	}
	b, tid, err := exchange(func(t [2]byte) []byte { return acSetC(t, eoj, command) })
	if err != nil {
		return fmt.Errorf("SetC outcome uncertain: %w", err)
	}
	if err = acSetResponse(b, tid, eoj, command.property); err != nil {
		return err
	}
	read, err := get(command.property)
	if err != nil || len(read) != 1 || read[0] != command.value {
		return fmt.Errorf("SetC not independently verified")
	}
	return nil
}
