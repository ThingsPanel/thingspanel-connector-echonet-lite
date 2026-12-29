package main

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"
)

func TestACControlReadback(t *testing.T) {
	for _, scenario := range []struct {
		name              string
		control           acControl
		getMap, setMap    bool
		reject, unchanged bool
		writes            int
	}{
		{"power", acPower(true), true, true, false, false, 1},
		{"unsupported-read", acPower(true), false, true, false, false, 0},
		{"unsupported-write", acPower(true), true, false, false, false, 0},
		{"rejected", acPower(true), true, true, true, false, 1},
		{"ack-without-state-change", acPower(true), true, true, false, true, 1},
		{"mode", acControl{property: 0xB0, value: 0x43}, true, true, false, false, 1},
		{"setpoint", acControl{property: 0xB3, value: 24, minimum: 18, maximum: 30}, true, true, false, false, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			temp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			lp := temp.LocalAddr().(*net.UDPAddr).Port
			temp.Close()
			old, oldListen := port, listenPort
			port = server.LocalAddr().(*net.UDPAddr).Port
			listenPort = lp
			defer func() { port = old; listenPort = oldListen }()
			done := make(chan int, 1)
			go func() {
				writes := 0
				defer func() { done <- writes }()
				_ = server.SetDeadline(time.Now().Add(1200 * time.Millisecond))
				state := scenario.control.value ^ 1
				tids := map[[2]byte]bool{}
				for {
					b := make([]byte, 512)
					n, from, e := server.ReadFromUDP(b)
					if e != nil {
						return
					}
					b = b[:n]
					if n < 14 {
						t.Error("short request")
						return
					}
					tid := [2]byte{b[2], b[3]}
					if tids[tid] {
						t.Error("reused TID")
					}
					tids[tid] = true
					epc := b[12]
					res := []byte{0x10, 0x81, b[2], b[3], 1, 0x30, 1, 5, 0xff, 1, 0x72, 1, epc}
					if b[10] == 0x61 {
						writes++
						if !bytes.Equal(b, acSetC(tid, [3]byte{1, 0x30, 1}, scenario.control)) {
							t.Error("incorrect SetC bytes")
							return
						}
						res[10] = 0x71
						res = append(res, 0)
						if scenario.reject {
							res[10] = 0x51
							res[13] = 1
							res = append(res, scenario.control.value)
						} else if !scenario.unchanged {
							state = scenario.control.value
						}
					} else if b[10] == 0x62 && b[11] == 1 && b[13] == 0 {
						if epc == 0x9F || epc == 0x9E {
							allowed := (epc == 0x9F && scenario.getMap) || (epc == 0x9E && scenario.setMap)
							advertised := byte(0x81)
							if allowed {
								advertised = scenario.control.property
							}
							res = append(res, 2, 1, advertised)
						} else if epc == scenario.control.property {
							res = append(res, 1, state)
						} else {
							t.Error("unexpected read")
							return
						}
					} else {
						t.Error("incorrect ESV")
						return
					}
					if _, e = server.WriteToUDP(res, &net.UDPAddr{IP: from.IP, Port: lp}); e != nil {
						return
					}
				}
			}()
			cfg := map[string]any{"host": "127.0.0.1", "device_class": "home_air_conditioner"}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err = setACAndReadback(ctx, cfg, scenario.control, func(context.Context) bool { return true })
			ok := scenario.getMap && scenario.setMap && !scenario.reject && !scenario.unchanged
			if (err == nil) != ok {
				t.Errorf("expected verified=%v got %v", ok, err)
			}
			if n := <-done; n != scenario.writes {
				t.Errorf("expected %d writes got %d", scenario.writes, n)
			}
		})
	}
}
func TestACPropertyMapsAndCommands(t *testing.T) {
	if _, e := acSetpoint(31, 18, 30); e == nil {
		t.Fatal("unverified setpoint accepted")
	}
	if x, e := acSetpoint(24, 18, 30); e != nil || x != (acControl{property: 0xB3, value: 24, minimum: 18, maximum: 30}) {
		t.Fatal("valid temperature failed")
	}
	if x, e := acMode("heat"); e != nil || x != (acControl{property: 0xB0, value: 0x43}) {
		t.Fatal("valid mode failed")
	}
	if _, e := acMode("arbitrary"); e == nil {
		t.Fatal("arbitrary mode accepted")
	}
	for _, bad := range [][]byte{nil, {2, 0x80}, {2, 0x80, 0x80}, {1, 0x43}, append([]byte{16}, make([]byte, 16)...)} {
		if _, e := acPropertyMap(bad); e == nil {
			t.Fatal("invalid map accepted")
		}
	}
	bitmap := append([]byte{16}, make([]byte, 16)...)
	for i := 1; i < len(bitmap); i++ {
		bitmap[i] = 8
	}
	m, e := acPropertyMap(bitmap)
	if e != nil || !m[0xB3] || m[0xA3] || len(m) != 16 {
		t.Fatal("bitmap decode")
	}
}
