# Verification (2026-12-27)

Go 1.25.5, Linux amd64. Actual local test commands: `go test -p 1 -count=1 -v ./...` (PASS 4/4), `go build -p 1 -buildvcs=false .` (exit 0; binary emitted outside repository).

* TestWireFixture: synthetic UDP socket fixture receives exact ECHONET Lite Get/E7 request, returns signed watts; SDK list entry point, discovery and telemetry decode pass.
* TestRejectResponses: mutated headers, object IDs, ESV, property and lengths rejected.
* TestBindingLifecycle: mock ThingsPanel service access reconciliation, credential update and unbind.
* TestSDKEntryPoints: health, service/device config forms, read-only command unsupported.

No real smart meter, IPv6 link-local/container network, MQTT telemetry receiver, signed installer or UI tested. No Docker image built. Initial VCS status error from non-git workspace was resolved using -buildvcs=false and rerun. Apache-2.0 candidate is subject to maintainer verification of copied runtime/SDK license notices.
