package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

type handler struct {
	info              sdk.ConnectorInfo
	mu                sync.RWMutex
	bound             map[string]map[string]any // platform device ID -> merged service and device config
	tokens            map[string]string
	clients           map[string]mqtt.Client
	reconcile         chan struct{}
	controlOwner      *acControlOwner
	commandSlots      chan struct{}
	bindingGeneration map[string]uint64
	bindingLife       map[string]context.Context
	cancelBinding     map[string]context.CancelFunc
	generation        uint64
}

func newHandler(info sdk.ConnectorInfo) *handler {
	return &handler{info: info, bound: map[string]map[string]any{}, tokens: map[string]string{}, clients: map[string]mqtt.Client{}, reconcile: make(chan struct{}, 1), commandSlots: make(chan struct{}, 8), bindingGeneration: map[string]uint64{}, bindingLife: map[string]context.Context{}, cancelBinding: map[string]context.CancelFunc{}}
}

func (h *handler) FormConfigFor(ctx context.Context, req sdk.FormConfigRequest) (sdk.FormConfig, error) {
	if req.FormType == "CFG" {
		return sdk.FormConfig{Schema: map[string]any{
			"type": "object", "title": "设备配置", "properties": map[string]any{},
		}}, nil
	}
	return h.FormConfig(ctx)
}

func (h *handler) RawFormDataFor(_ context.Context, req sdk.FormConfigRequest) (any, bool, error) {
	if req.FormType == "VCRT" {
		return map[string]any{}, true, nil
	}
	return nil, false, nil
}

func (h *handler) ListDevices(ctx context.Context, req sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	var cfg map[string]any
	if err := json.Unmarshal([]byte(req.Voucher), &cfg); err != nil {
		return sdk.DeviceListResponse{}, fmt.Errorf("invalid access-point voucher: %w", err)
	}
	cfg, err := driverConfig(cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	source, err := accessSourceID(cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	items, err := Discover(ctx, cfg)
	if err != nil {
		return sdk.DeviceListResponse{}, err
	}
	list := make([]sdk.DiscoveredDevice, 0, len(items))
	seen := map[string]bool{}
	for _, d := range items {
		if d.ID == "" || seen[d.ID] {
			return sdk.DeviceListResponse{}, fmt.Errorf("empty or duplicate remote id")
		}
		seen[d.ID] = true
		number := deviceNumber(source, d.ID)
		list = append(list, sdk.DiscoveredDevice{DeviceName: d.Name, DeviceNumber: number, Description: d.Description, ProtocolConfig: marshal(map[string]any{"remote_id": d.ID, "device_number": number})})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].DeviceNumber < list[j].DeviceNumber })
	page, size := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if page-1 > len(list)/size {
		return sdk.DeviceListResponse{Total: len(list), List: []sdk.DiscoveredDevice{}}, nil
	}
	start := (page - 1) * size
	end := start + min(size, len(list)-start)
	return sdk.DeviceListResponse{Total: len(list), List: list[start:end]}, nil
}

// Called under h.mu. Revoke previous command lifetime before the binding changes.
func (h *handler) renewBinding(id string) {
	if cancel := h.cancelBinding[id]; cancel != nil {
		cancel()
	}
	h.generation++
	h.bindingGeneration[id] = h.generation
	h.bindingLife[id], h.cancelBinding[id] = context.WithCancel(context.Background())
}
func (h *handler) OnDeviceAdd(_ context.Context, req sdk.DeviceAddRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.bindingLife[req.DeviceID] == nil || h.tokens[req.DeviceID] != req.AccessToken || !sameConfig(h.bound[req.DeviceID], req.DeviceConfig) {
		h.renewBinding(req.DeviceID)
		if client := h.clients[req.DeviceID]; client != nil {
			client.Disconnect(250)
		}
		delete(h.clients, req.DeviceID)
	}
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	h.tokens[req.DeviceID] = req.AccessToken
	return nil
}
func (h *handler) OnConfigUpdate(_ context.Context, req sdk.ConfigUpdateRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !sameConfig(h.bound[req.DeviceID], req.DeviceConfig) {
		h.renewBinding(req.DeviceID)
		if c := h.clients[req.DeviceID]; c != nil {
			c.Disconnect(250)
		}
		delete(h.clients, req.DeviceID)
	}
	h.bound[req.DeviceID] = clone(req.DeviceConfig)
	return nil
}
func (h *handler) OnDeviceDelete(_ context.Context, req sdk.DeviceDeleteRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cancel := h.cancelBinding[req.DeviceID]; cancel != nil {
		cancel()
	}
	delete(h.cancelBinding, req.DeviceID)
	delete(h.bindingLife, req.DeviceID)
	delete(h.bindingGeneration, req.DeviceID)
	delete(h.bound, req.DeviceID)
	delete(h.tokens, req.DeviceID)
	if c := h.clients[req.DeviceID]; c != nil {
		c.Disconnect(250)
	}
	delete(h.clients, req.DeviceID)
	return nil
}
func (h *handler) OnEvent(context.Context, sdk.EventNotification) error {
	select {
	case h.reconcile <- struct{}{}:
	default:
	}
	return nil
}

func value(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}
func marshal(v any) string { b, _ := json.Marshal(v); return string(b) }
func clone(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// One authorized AC object per service access. CE v1.4.9 namespaces IDs by
// tenant and service access, so a fixed local default is stable across DHCP
// changes and separate access points. Preserve all explicitly configured IDs
// and never silently alter the legacy meter identity contract.
func accessSourceID(cfg map[string]any) (string, error) {
	if s := value(cfg, "source_id"); s != "" {
		return s, nil
	}
	if value(cfg, "device_class") == "home_air_conditioner" {
		return "ac-local", nil
	}
	return "", fmt.Errorf("智能电表须填写接入点唯一编号（沿用旧配置）")
}
func deviceNumber(source, id string) string {
	digest := sha256.Sum256([]byte(marshal([]string{"echonet-lite", source, id})))
	return fmt.Sprintf("tp-%x", digest[:14])
}

type Device struct{ ID, Name, Description string }

func (h *handler) FormConfig(context.Context) (sdk.FormConfig, error) {
	s := Schema()
	for k, raw := range s["properties"].(map[string]any) {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		lower := strings.ToLower(k)
		if p["format"] == "password" || strings.Contains(lower, "password") || strings.HasSuffix(lower, "token") || strings.HasSuffix(lower, "api_key") {
			p["inputType"] = "password"
		}
	}
	s["properties"].(map[string]any)["source_id"] = map[string]any{"type": "string", "title": "接入点唯一编号", "description": "空调可留空，电表必填；已有绑定请沿用原编号。"}
	return sdk.FormConfig{Schema: s}, nil
}
func (h *handler) snapshot() (map[string]map[string]any, map[string]string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	cfg := map[string]map[string]any{}
	tok := map[string]string{}
	for id, c := range h.bound {
		cfg[id] = clone(c)
		tok[id] = h.tokens[id]
	}
	return cfg, tok
}

func (h *handler) runTelemetry(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			for _, cancel := range h.cancelBinding {
				cancel()
			}
			for _, c := range h.clients {
				c.Disconnect(250)
			}
			h.mu.Unlock()
			return
		case <-ticker.C:
			h.publishTelemetry(ctx)
		}
	}
}

func (h *handler) publishTelemetry(ctx context.Context) {
	if h.info.MQTTBroker == "" {
		return
	}
	configs, tokens := h.snapshot()
	groups, sources := groupSources(configs)
	for key, ids := range groups {
		if ctx.Err() != nil {
			return
		}
		call, cancel := context.WithTimeout(ctx, 15*time.Second)
		cfg, err := driverConfig(sources[key])
		if err != nil {
			cancel()
			continue
		}
		readings, err := Collect(call, cfg)
		cancel()
		if err != nil {
			slog.Warn("collection failed", "driver", "echonet-lite", "count", len(ids))
			continue
		}
		for _, deviceID := range ids {
			data := readings[value(configs[deviceID], "remote_id")]
			if len(data) == 0 {
				continue
			}
			h.mu.RLock()
			valid := sameConfig(h.bound[deviceID], configs[deviceID]) && h.tokens[deviceID] == tokens[deviceID]
			h.mu.RUnlock()
			if !valid {
				continue
			}
			m := h.mqttClient(deviceID, tokens[deviceID])
			if m == nil {
				continue
			}
			payload, err := json.Marshal(data)
			if err != nil {
				continue
			}
			t := m.Publish("devices/telemetry", 0, false, payload)
			if !t.WaitTimeout(5*time.Second) || t.Error() != nil {
				continue
			}
			st := m.Publish("devices/status/"+deviceID, 0, false, []byte("1"))
			st.WaitTimeout(5 * time.Second)
		}
	}

}
func (h *handler) mqttClient(deviceID, token string) mqtt.Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if token == "" || h.tokens[deviceID] != token {
		return nil
	}
	if client := h.clients[deviceID]; client != nil {
		if client.IsConnected() {
			return client
		}
		client.Disconnect(250)
		delete(h.clients, deviceID)
	}
	opts := mqtt.NewClientOptions().AddBroker(h.info.MQTTBroker).SetClientID("echonet-lite-" + deviceID).SetUsername(token).SetConnectTimeout(5 * time.Second).SetAutoReconnect(false)
	if pass, ok := h.bound[deviceID]["_tp_password"].(string); ok && pass != "" {
		opts.SetPassword(pass)
	}
	c := mqtt.NewClient(opts)
	t := c.Connect()
	if !t.WaitTimeout(6*time.Second) || t.Error() != nil {
		return nil
	}
	h.clients[deviceID] = c
	if cfg, err := driverConfig(h.bound[deviceID]); err == nil && h.controlOwner.eligible(cfg) && h.controlOwner.authorizedBinding(deviceID, cfg) && acCommandNumber.MatchString(value(cfg, "device_number")) {
		gen := h.bindingGeneration[deviceID]
		topic := "plugin/echonet-lite/devices/command/" + value(cfg, "device_number") + "/+"
		sub := c.Subscribe(topic, 1, func(client mqtt.Client, m mqtt.Message) {
			if m.Retained() || len(m.Payload()) > 4096 {
				return
			}
			select {
			case h.commandSlots <- struct{}{}:
				body, topic := append([]byte(nil), m.Payload()...), m.Topic()
				go func() {
					defer func() { <-h.commandSlots }()
					h.receiveACCommand(client, deviceID, gen, topic, body, false)
				}()
			default:
			}
		})
		if !sub.WaitTimeout(5*time.Second) || sub.Error() != nil {
			slog.Warn("ECHONET command subscription unavailable; telemetry stays enabled")
		}
	}
	return c
}

func groupSources(configs map[string]map[string]any) (map[string][]string, map[string]map[string]any) {
	groups := map[string][]string{}
	sources := map[string]map[string]any{}
	for id, cfg := range configs {
		source := clone(cfg)
		delete(source, "device_number")
		delete(source, "remote_id")
		delete(source, "_tp_password")
		key := marshal(source)
		delete(source, "_tp_scope")
		groups[key] = append(groups[key], id)
		sources[key] = source
	}
	return groups, sources
}
