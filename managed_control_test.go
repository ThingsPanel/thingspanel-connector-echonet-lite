package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

type acTestClient struct {
	mqtt.Client
	mu   sync.Mutex
	acks []string
}

func (c *acTestClient) IsConnected() bool { return true }
func (c *acTestClient) Publish(topic string, qos byte, retained bool, payload interface{}) mqtt.Token {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acks = append(c.acks, topic+" "+string(payload.([]byte)))
	return &acTestToken{}
}
func (c *acTestClient) Disconnect(uint) {}

type acTestToken struct{}

func (*acTestToken) Wait() bool                     { return true }
func (*acTestToken) WaitTimeout(time.Duration) bool { return true }
func (*acTestToken) Done() <-chan struct{}          { c := make(chan struct{}); close(c); return c }
func (*acTestToken) Error() error                   { return nil }
func TestManagedACOwnerGate(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const number = "svc-lab-air-conditioner"
	const body = `{"method":"set_power","params":{"on":true}}`
	const cmd1 = "22222222-2222-4222-8222-222222222222"
	const cmd2 = "33333333-3333-4333-8333-333333333333"
	const cmd3 = "44444444-4444-4444-8444-444444444444"
	cfg := map[string]any{"host": "127.0.0.1", "source_id": "lab", "device_class": "home_air_conditioner", "enable_control": true}
	dev := map[string]any{"id": id, "device_number": number, "voucher": map[string]any{"username": "fixture", "password": "test"}, "protocol_config": map[string]any{"remote_id": "air-conditioner"}}
	access := map[string]any{"id": "access", "tenant_id": "tenant", "voucher": cfg, "devices": []any{dev}}
	var available, fresh atomic.Bool
	fresh.Store(true)
	available.Store(true)
	var claimsMu sync.Mutex
	claims := map[string]string{}
	sum := sha256.Sum256([]byte(body))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-runtime" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/api/v1/plugin/service/access/list" {
			var rows []any
			if fresh.Load() {
				rows = []any{access}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
			return
		}
		if !available.Load() {
			w.WriteHeader(404)
			return
		}
		var req acOwnerRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.DeviceID != id || req.WireSHA256 != hex.EncodeToString(sum[:]) {
			w.WriteHeader(403)
			return
		}
		claimsMu.Lock()
		defer claimsMu.Unlock()
		resp := acOwnerResponse{}
		switch r.URL.Path {
		case "/api/v1/plugin/commands/claim":
			if req.CommandID == cmd3 {
				w.WriteHeader(403)
				return
			}
			resp.State = claims[req.CommandID]
			if resp.State == "" {
				claims[req.CommandID] = "claimed"
				resp.State = "execute"
				resp.ClaimToken = strings.Repeat("a", 64)
				resp.ExpiresAt = time.Now().Add(30 * time.Second).UnixMilli()
			}
		case "/api/v1/plugin/commands/complete":
			if claims[req.CommandID] != "claimed" || req.ClaimToken != strings.Repeat("a", 64) {
				w.WriteHeader(403)
				return
			}
			claims[req.CommandID] = req.Result
			resp.State = req.Result
		default:
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": resp})
	}))
	defer server.Close()
	platform := sdk.NewPlatformClient(sdk.ConnectorInfo{BackendURL: server.URL, RuntimeToken: "fixture-runtime", ServiceIdentifier: "echonet-lite"}, nil)
	owner, e := newACControlOwner(platform, id+"=127.0.0.1/1")
	if e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{id + "=8.8.8.8/1", id + "=127.0.0.1/0", id + "=127.0.0.1/1," + cmd2 + "=127.0.0.1/1"} {
		if _, e := newACControlOwner(platform, raw); e == nil {
			t.Fatal("invalid operator scope accepted")
		}
	}
	h := newHandler(sdk.ConnectorInfo{})
	h.controlOwner = owner
	// Real UDP fixture; MQTT delivery/ACK adapter is a test double, not a real broker.
	udp, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer udp.Close()
	tmp, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	lp := tmp.LocalAddr().(*net.UDPAddr).Port
	tmp.Close()
	old, oldListen := port, listenPort
	port = udp.LocalAddr().(*net.UDPAddr).Port
	listenPort = lp
	defer func() { port = old; listenPort = oldListen }()
	var packets, writes atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		var state byte = 0x31
		for {
			b := make([]byte, 128)
			n, a, e := udp.ReadFromUDP(b)
			if e != nil {
				return
			}
			if n < 14 {
				return
			}
			packets.Add(1)
			res := []byte{0x10, 0x81, b[2], b[3], 1, 0x30, 1, 5, 0xff, 1, 0x72, 1, b[12]}
			if b[10] == 0x61 {
				if n != 15 {
					return
				}
				writes.Add(1)
				state = b[14]
				res[10] = 0x71
				res = append(res, 0)
			} else if b[12] == 0x9e || b[12] == 0x9f {
				res = append(res, 2, 1, 0x80)
			} else {
				res = append(res, 1, state)
			}
			if _, e = udp.WriteToUDP(res, &net.UDPAddr{IP: a.IP, Port: lp}); e != nil {
				return
			}
		}
	}()
	defer func() { udp.Close(); <-done }()
	if e = h.OnDeviceAdd(context.Background(), sdk.DeviceAddRequest{DeviceID: id, DeviceConfig: acBindingConfig(access, dev), AccessToken: "fixture"}); e != nil {
		t.Fatal(e)
	}
	client := &acTestClient{}
	h.clients[id] = client
	generation := h.bindingGeneration[id]
	send := func(command, raw string, retained bool) {
		h.receiveACCommand(client, id, generation, "plugin/echonet-lite/devices/command/"+number+"/"+command, []byte(raw), retained)
	}
	available.Store(false)
	send(cmd1, body, false)
	if packets.Load() != 0 || len(client.acks) != 0 {
		t.Fatal("old platform wrote or ACKed")
	}
	available.Store(true)
	fresh.Store(false)
	send(cmd1, body, false)
	if packets.Load() != 0 || len(client.acks) != 0 {
		t.Fatal("stale scope wrote")
	}
	fresh.Store(true)
	send(cmd3, body, false)
	send(cmd1, body, true)
	send(cmd1, `{"method":"set_power","params":{"on":true,"on":false}}`, false)
	if packets.Load() != 0 || len(client.acks) != 0 {
		t.Fatal("denied or malformed delivery wrote")
	}
	send(cmd1, body, false)
	send(cmd1, body, false)
	if writes.Load() != 1 || len(client.acks) != 2 || !strings.HasSuffix(client.acks[0], `{"result":0}`) {
		t.Fatalf("unexpected physical writes=%d ACK=%v", writes.Load(), client.acks)
	}
	changed := acBindingConfig(access, dev)
	changed["instance"] = 2
	if e = h.OnConfigUpdate(context.Background(), sdk.ConfigUpdateRequest{DeviceID: id, DeviceConfig: changed}); e != nil {
		t.Fatal(e)
	}
	send(cmd2, body, false)
	if writes.Load() != 1 || len(client.acks) != 2 {
		t.Fatal("old binding wrote")
	}
}
