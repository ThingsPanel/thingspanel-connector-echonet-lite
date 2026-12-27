# ECHONET Lite low-voltage smart meter (E7)

Apache-2.0 growth candidate. One authorized, already network-reachable ECHONET Lite low-voltage meter per ThingsPanel access point. Reads only signed instantaneous watts (EPC 0xE7 on EOJ 0x0288xx); not general ECHONET Lite class coverage or Wi-SUN B-route commissioning.

## Access point

- `host`: meter IP, including IPv6 zone if needed. Enter only previously authorized, reachable unicast endpoint. `instance` (1–127, default 1), optional `name`, unique stable `source_id`.
- Read request is ECHONET Lite format 1 UDP, destination port 3610, controller source object 05FF01, Get (0x62), EPC E7. The protocol uses destination port 3610 for response as well, so connector binds local UDP/3610 and serializes request/reply windows. Expose that exact UDP port and configure container routing/firewall as needed; don't publish it broadly. Verify host hardware/namespace can reach IPv6 link-local peer.
- The code accepts Get_Res (0x72) only from configured meter address and checks transaction ID, objects, EPC and frame length. Refused/invalid/malformed response generates no telemetry.
- `instantaneous_power_w` is signed big-endian 4-byte watts, without sign reversal; bounds exclude unavailable sentinels. `observed_at` is successful collection time, not a meter-issued timestamp. Poll every 30s; no other EPC, cumulative energy conversion, historical records, multicast discovery, notifications or write operations.

Official references: [ECHONET Lite v1.14 Part II communication protocol](https://echonet.jp/wp/wp-content/uploads/pdf/General/Standard/ECHONET_lite_V1_14_en/ECHONET-Lite_Ver.1.14%2802%29_E.pdf); [Low-voltage smart meter AIF v1.10](https://echonet.jp/wp/wp-content/uploads/pdf/General/Standard/AIF/lvsm/lvsm_aif_ver1.10_e.pdf), E7; [Detailed Device Objects Release R](https://echonet.jp/wp/wp-content/uploads/pdf/General/Standard/Release/Release_R/Appendix_Release_R_rev1_E.pdf), §3.3.25.

## Test and deployment

`go test ./...` uses a local UDP socket fixture (alternate port only in tests), validates exact read request bytes, signed watts and malformed transaction/field rejection. `go build .` builds SDK executable. Set `CONNECTOR_SERVICE_IDENTIFIER=echonet-lite`, SDK platform/MQTT environment. Dockerfile, manifest and example catalog need real image digest and signed installation. UDP 3610 route/config and actual ThingsPanel binding/MQTT/UI evaluation require target installation; no real smart meter tested.
