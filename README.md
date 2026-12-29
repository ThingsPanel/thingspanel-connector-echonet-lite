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

## Local home air conditioner profile (review candidate, not released)

For Mitsubishi Electric adapters MAC-568IF-E / MAC-578IF-E / MAC-588IF-E, the manufacturer documents native local ECHONET Lite when enabled in the Wi-Fi app settings. This directly connects ThingsPanel to a compatible unit, with no Home Assistant, cloud credentials or additional hardware if the supported adapter is already installed. See [Mitsubishi Electric official compatibility and security guidance](https://mitsubishi-electric.co.nz/wifi/learn_echonet.aspx). Other models may not support the same interface. Use a private authorized network: ECHONET Lite itself is not authenticated. Never expose UDP/3610 to the public Internet.

The candidate adds an optional access-point device class selection, defaulting to the existing smart meter. Select household air conditioner, supply its authorized LAN IP and instance (default 1); the same discovery/binding flow uses a distinct AC remote ID. ECHONET class 0130 GET of status/operation mode/setpoint/room temperature is standard ([Appendix Release Q, §3.2.1](https://echonet.jp/wp/wp-content/uploads/pdf/General/Standard/Release/Release_Q/Appendix_Release_Q_E.pdf)). Invalid/sentinel temperatures are omitted, not fabricated; preserve valid zero/signed temperature. No automatic writing in this review: narrow power/mode/setpoint controls require platform command authority and verified readback, model limits and actual adapter tests. Native cloud-only models require a different official path. Home Assistant bridge is only a fallback for existing HA installations. For commercial HVAC, prefer authorized standard BACnet/Modbus interfaces, e.g. [Intesis compatibility guide](https://www.hms-networks.com/support/tech-support/kb-articles/11291649949842-Mitsubishi-Electric-Compatibilities). No physical Mitsubishi device or marketplace publication claimed.
