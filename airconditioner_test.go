package main

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestHomeACRealUDP(t *testing.T) {
	server, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer server.Close()
	tmp, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	lp := tmp.LocalAddr().(*net.UDPAddr).Port
	tmp.Close()
	old, oldListen := port, listenPort
	port = server.LocalAddr().(*net.UDPAddr).Port
	listenPort = lp
	defer func() { port = old; listenPort = oldListen }()
	done := make(chan error, 1)
	go func() {
		_ = server.SetDeadline(time.Now().Add(4 * time.Second))
		for i := 0; i < 3; i++ {
			p := make([]byte, 128)
			n, a, e := server.ReadFromUDP(p)
			if e != nil {
				done <- e
				return
			}
			want := batchGet([2]byte{p[2], p[3]}, [3]byte{1, 0x30, 2}, acProperties)
			if string(p[:n]) != string(want) {
				t.Error("incorrect batched HVAC request")
			}
			res := []byte{0x10, 0x81, p[2], p[3], 1, 0x30, 2, 5, 0xff, 1, 0x72, 4, 0x80, 1, 0x31, 0xB0, 1, 0x43, 0xB3, 1, 24, 0xBB, 1, 0xFB}
			if i == 2 {
				res[len(res)-1] = 0x7e
			}
			if _, e := server.WriteToUDP(res, &net.UDPAddr{IP: a.IP, Port: lp}); e != nil {
				done <- e
				return
			}
		}
		done <- nil
	}()
	cfg := map[string]any{"host": "127.0.0.1", "device_class": "home_air_conditioner", "instance": 2, "source_id": ""}
	assertDiscoveryEntry(t, cfg, "air-conditioner")
	x, e := Collect(context.Background(), cfg)
	if e != nil || x["air-conditioner"]["room_temperature_c"] != -5 || x["air-conditioner"]["power_on"] != false || x["air-conditioner"]["mode"] != "heat" || x["air-conditioner"]["target_temperature_c"] != 24 {
		t.Fatalf("bad HVAC readback %v %v", x, e)
	}
	x, e = Collect(context.Background(), cfg)
	if e != nil || x["air-conditioner"]["room_temperature_c"] != nil || x["air-conditioner"]["target_temperature_c"] != 24 {
		t.Fatalf("sentinel not omitted %v %v", x, e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}
func TestHomeACMalformedAndScope(t *testing.T) {
	b := []byte{0x10, 0x81, 1, 2, 1, 0x30, 1, 5, 0xff, 1, 0x72, 4, 0x80, 1, 0x30, 0xB0, 1, 0x42, 0xB3, 1, 23, 0xBB, 1, 0}
	for _, i := range []int{0, 1, 2, 4, 6, 7, 9, 10, 11, 12, 13, 15, 16, 18, 19, 21, 22} {
		v := append([]byte{}, b...)
		v[i] ^= 1
		if _, e := parseACResponse(v, [2]byte{1, 2}, [3]byte{1, 0x30, 1}); e == nil {
			t.Fatalf("accepted malformed mutation %d", i)
		}
	}
	for _, v := range [][]byte{b[:len(b)-1], append(append([]byte{}, b...), 0), append([]byte{}, b[:7]...)} {
		if _, e := parseACResponse(v, [2]byte{1, 2}, [3]byte{1, 0x30, 1}); e == nil {
			t.Fatal("accepted malformed frame")
		}
	}
	if _, _, e := objectAddress(map[string]any{"host": "8.8.8.8", "device_class": "home_air_conditioner"}); e == nil {
		t.Fatal("public HVAC destination accepted")
	}
	a, eoj, e := objectAddress(map[string]any{"host": "127.0.0.1"})
	if e != nil || a == "" || eoj != [3]byte{2, 0x88, 1} {
		t.Fatal("legacy meter default changed")
	}
}

func TestAccessIdentityCompatibility(t *testing.T) {
	for _, c := range []map[string]any{{"device_class": "home_air_conditioner", "host": "192.168.1.4"}, {"device_class": "home_air_conditioner", "host": "192.168.1.8"}} {
		s, e := accessSourceID(c)
		if e != nil || s != "ac-local" {
			t.Fatalf("automatic AC identity %q %v", s, e)
		}
	}
	for _, c := range []map[string]any{{"source_id": "old-meter"}, {"device_class": "home_air_conditioner", "source_id": "old-ac-source"}} {
		s, e := accessSourceID(c)
		if e != nil || s != c["source_id"] {
			t.Fatal("explicit ID changed")
		}
	}
	if _, e := accessSourceID(map[string]any{}); e == nil {
		t.Fatal("legacy meter silently accepted blank ID")
	}
}
