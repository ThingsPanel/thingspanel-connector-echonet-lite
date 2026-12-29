package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

var acCommandNumber = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
var acCommandID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
var acClaimToken = regexp.MustCompile(`^[a-f0-9]{64}$`)

type acControlOwner struct {
	platform *sdk.PlatformClient
	// Exact IPs individually approved by the operator, not tenant-supplied subnets.
	allowed map[string]acApprovedBinding
}

type acApprovedBinding struct {
	ip       netip.Addr
	instance byte
}

func newACControlOwner(platform *sdk.PlatformClient, raw string) (*acControlOwner, error) {
	o := &acControlOwner{platform: platform, allowed: map[string]acApprovedBinding{}}
	seen := map[acApprovedBinding]bool{}
	for _, s := range strings.Split(raw, ",") {
		id, address, ok := strings.Cut(strings.TrimSpace(s), "=")
		host, instance, instanceOK := strings.Cut(address, "/")
		ip, e := netip.ParseAddr(host)
		i, ie := strconv.Atoi(instance)
		if !ok || !instanceOK || ie != nil || i < 1 || i > 127 || !acCommandID.MatchString(id) || e != nil || ip.Is4In6() || !ip.Is4() || (!ip.IsPrivate() && !ip.IsLoopback()) {
			return nil, errors.New("explicit platform device UUID=private IPv4/instance bindings required")
		}
		if _, exists := o.allowed[id]; exists {
			return nil, errors.New("duplicate binding")
		}
		b := acApprovedBinding{ip, byte(i)}
		if seen[b] {
			return nil, errors.New("duplicate physical object binding")
		}
		seen[b] = true
		o.allowed[id] = b
	}
	if len(o.allowed) == 0 || len(o.allowed) > 256 || platform == nil {
		return nil, errors.New("managed control configuration unavailable")
	}
	return o, nil
}
func (o *acControlOwner) eligible(cfg map[string]any) bool {
	if o == nil || value(cfg, "device_class") != "home_air_conditioner" || value(cfg, "remote_id") != "air-conditioner" {
		return false
	}
	c, ok := cfg["enable_control"].(bool)
	if !ok || !c {
		return false
	}
	return true
}
func (o *acControlOwner) authorizedBinding(id string, cfg map[string]any) bool {
	if o == nil {
		return false
	}
	ip, e := netip.ParseAddr(value(cfg, "host"))
	_, eoj, err := objectAddress(cfg)
	return e == nil && err == nil && o.allowed[id] == (acApprovedBinding{ip, eoj[2]})
}

type acOwnerRequest struct {
	CommandID  string `json:"command_id"`
	DeviceID   string `json:"device_id"`
	WireSHA256 string `json:"wire_sha256"`
	ClaimToken string `json:"claim_token,omitempty"`
	Result     string `json:"result,omitempty"`
}
type acOwnerResponse struct {
	State      string `json:"state"`
	ClaimToken string `json:"claim_token,omitempty"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
}

func (o *acControlOwner) call(ctx context.Context, op string, req acOwnerRequest) (acOwnerResponse, error) {
	var out acOwnerResponse
	raw, e := o.platform.Post(ctx, "/api/v1/plugin/commands/"+op, req)
	if e != nil {
		return out, e
	}
	if json.Unmarshal(raw, &out) != nil || out.State == "" {
		return out, errors.New("invalid command owner response")
	}
	return out, nil
}
func configInt(cfg map[string]any, key string) (int, bool) {
	switch v := cfg[key].(type) {
	case int:
		return v, true
	case float64:
		if v == float64(int(v)) {
			return int(v), true
		}
	}
	return 0, false
}
func acTypedCommand(cfg map[string]any, obj map[string]any) (acControl, error) {
	method, ok := obj["method"].(string)
	params, pok := obj["params"].(map[string]any)
	if !ok || !pok || len(obj) != 2 || len(params) != 1 {
		return acControl{}, errors.New("invalid command")
	}
	switch method {
	case "set_power":
		if on, ok := params["on"].(bool); ok {
			return acPower(on), nil
		}
	case "set_mode":
		// Modes vary by indoor unit. Require its explicitly configured supported range.
		if mode, ok := params["mode"].(string); ok {
			for _, s := range strings.Split(value(cfg, "allowed_modes"), ",") {
				if strings.TrimSpace(s) == mode {
					return acMode(mode)
				}
			}
		}
	case "set_temperature":
		v, ok := configInt(params, "temperature_c")
		min, mok := configInt(cfg, "minimum_temperature_c")
		max, xok := configInt(cfg, "maximum_temperature_c")
		if ok && mok && xok {
			return acSetpoint(v, min, max)
		}
	}
	return acControl{}, errors.New("invalid or unconfigured command parameter")
}
func acBindingConfig(access, dev map[string]any) map[string]any {
	cfg := clone(parseMap(access["voucher"]))
	cfg["_tp_scope"] = marshal([]any{access["tenant_id"], access["id"]})
	cfg["remote_id"] = value(parseMap(dev["protocol_config"]), "remote_id")
	delete(cfg, "device_number")
	if n := value(dev, "device_number"); n != "" {
		cfg["device_number"] = n
	}
	cfg["_tp_password"], _ = parseMap(dev["voucher"])["password"].(string)
	return cfg
}
func (o *acControlOwner) fresh(ctx context.Context, id, token string, cfg map[string]any) bool {
	raw, e := o.platform.ServiceAccessList(ctx)
	if e != nil {
		return false
	}
	var rows []map[string]any
	if json.Unmarshal(raw, &rows) != nil {
		return false
	}
	matches := 0
	for _, a := range rows {
		devices, _ := a["devices"].([]any)
		for _, v := range devices {
			d, ok := v.(map[string]any)
			if !ok || value(d, "id") != id {
				continue
			}
			currentToken, _ := parseMap(d["voucher"])["username"].(string)
			if currentToken == token && sameConfig(acBindingConfig(a, d), cfg) {
				matches++
			}
		}
	}
	return matches == 1
}
func (h *handler) receiveACCommand(client mqtt.Client, id string, gen uint64, topic string, body []byte, retained bool) {
	if retained || h.controlOwner == nil {
		return
	}
	h.mu.RLock()
	cfg, token, life := clone(h.bound[id]), h.tokens[id], h.bindingLife[id]
	current := h.clients[id] == client && h.bindingGeneration[id] == gen && life != nil && life.Err() == nil
	h.mu.RUnlock()
	if !current {
		return
	}
	normalized, err := driverConfig(cfg)
	if err != nil || !h.controlOwner.eligible(normalized) || !h.controlOwner.authorizedBinding(id, normalized) {
		return
	}
	number := value(cfg, "device_number")
	prefix := "plugin/echonet-lite/devices/command/" + number + "/"
	if !acCommandNumber.MatchString(number) || !strings.HasPrefix(topic, prefix) {
		return
	}
	cmdID := strings.TrimPrefix(topic, prefix)
	if !acCommandID.MatchString(cmdID) {
		return
	}
	obj, e := parseWireCommand(body)
	if e != nil {
		return
	}
	action, e := acTypedCommand(normalized, obj)
	if e != nil {
		return
	}
	ctx, cancel := context.WithTimeout(life, 15*time.Second)
	defer cancel()
	stillCurrent := func() bool {
		h.mu.RLock()
		defer h.mu.RUnlock()
		return h.bindingGeneration[id] == gen && h.clients[id] == client && h.tokens[id] == token && sameConfig(h.bound[id], cfg) && life.Err() == nil
	}
	if !stillCurrent() || !h.controlOwner.fresh(ctx, id, token, cfg) || !stillCurrent() {
		return
	}
	sum := sha256.Sum256(body)
	req := acOwnerRequest{CommandID: cmdID, DeviceID: id, WireSHA256: hex.EncodeToString(sum[:])}
	claim, e := h.controlOwner.call(ctx, "claim", req)
	if e != nil {
		return
	}
	result := -1
	switch claim.State {
	case "verified":
		if claim.ClaimToken == "" {
			result = 0
		}
	case "failed", "uncertain":
		if claim.ClaimToken == "" {
			result = 1
		}
	case "execute":
		expiry := time.UnixMilli(claim.ExpiresAt)
		if !acClaimToken.MatchString(claim.ClaimToken) || !expiry.After(time.Now()) || expiry.After(time.Now().Add(24*time.Hour)) {
			return
		}
		run, stop := context.WithDeadline(ctx, expiry)
		e := setACAndReadback(run, normalized, action, func(ctx context.Context) bool {
			return stillCurrent() && h.controlOwner.fresh(ctx, id, token, cfg) && stillCurrent()
		})
		verified := e == nil && stillCurrent() && run.Err() == nil
		stop()
		req.Result = "uncertain"
		if verified {
			req.Result = "verified"
		}
		req.ClaimToken = claim.ClaimToken
		done, e := h.controlOwner.call(ctx, "complete", req)
		if e == nil && done.State == req.Result && done.ClaimToken == "" {
			result = 1
			if verified {
				result = 0
			}
		}
	}
	if result < 0 || !stillCurrent() || ctx.Err() != nil || !client.IsConnected() {
		return
	}
	// Serialize the final binding check with callbacks. Scope the standard ACK to this device connection.
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.bindingGeneration[id] != gen || h.clients[id] != client || life.Err() != nil {
		return
	}
	t := client.Publish("devices/command/response/"+cmdID, 1, false, []byte(fmt.Sprintf(`{"result":%d}`, result)))
	t.WaitTimeout(3 * time.Second)
}
