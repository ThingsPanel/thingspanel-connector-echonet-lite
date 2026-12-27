package main

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func TestWireFixture(t *testing.T) {
	srv, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer srv.Close()
	temp, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	lp := temp.LocalAddr().(*net.UDPAddr).Port
	temp.Close()
	prev, p2 := port, listenPort
	port = srv.LocalAddr().(*net.UDPAddr).Port
	listenPort = lp
	defer func() { port = prev; listenPort = p2 }()
	done := make(chan error, 1)
	go func() {
		_ = srv.SetDeadline(time.Now().Add(4 * time.Second))
		for i := 0; i < 3; i++ {
			p := make([]byte, 128)
			n, a, e := srv.ReadFromUDP(p)
			if e != nil {
				done <- e
				return
			}
			req := getRequest([2]byte{p[2], p[3]}, [3]byte{2, 0x88, 1}, 0xe7)
			if string(p[:n]) != string(req) {
				t.Error("wrong GET wire packet")
			}
			ret := []byte{0x10, 0x81, p[2], p[3], 2, 0x88, 1, 5, 0xff, 1, 0x72, 1, 0xe7, 4, 0, 0, 0, 0}
			v := int32(-123)
			binary.BigEndian.PutUint32(ret[14:], uint32(v))
			if _, e := srv.WriteToUDP(ret, &net.UDPAddr{IP: a.IP, Port: lp}); e != nil {
				done <- e
				return
			}
		}
		done <- nil
	}()
	cfg := map[string]any{"host": "127.0.0.1", "source_id": "meter"}
	assertDiscoveryEntry(t, cfg, "meter")
	d, e := Discover(context.Background(), cfg)
	if e != nil || len(d) != 1 || d[0].ID != "meter" {
		t.Fatalf("%v %v", d, e)
	}
	m, e := Collect(context.Background(), cfg)
	if e != nil || m["meter"]["instantaneous_power_w"] != int32(-123) {
		t.Fatalf("%v %v", m, e)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
}
func TestRejectResponses(t *testing.T) {
	b := []byte{0x10, 0x81, 1, 2, 2, 0x88, 1, 5, 0xff, 1, 0x72, 1, 0xe7, 4, 0, 0, 0, 1}
	if _, e := parseProperty(b, [2]byte{1, 2}, [3]byte{2, 0x88, 1}, 0xe7); e != nil {
		t.Fatal(e)
	}
	for _, idx := range []int{0, 1, 2, 5, 8, 10, 11, 12, 13} {
		v := append([]byte{}, b...)
		v[idx] ^= 1
		if _, e := parseProperty(v, [2]byte{1, 2}, [3]byte{2, 0x88, 1}, 0xe7); e == nil {
			t.Fatalf("accepted mutation %d", idx)
		}
	}
}
