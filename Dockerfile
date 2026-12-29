FROM golang:1.25.5-alpine AS build
RUN apk add --no-cache python3
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go list -m -json all > /tmp/modules.json && python3 ci/release-license.py /src /tmp/plugin-licenses /tmp/modules.json > /tmp/license-inventory.json
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app .
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /app /app
COPY --from=build /tmp/plugin-licenses /usr/share/doc/plugin/
COPY --from=build /tmp/license-inventory.json /usr/share/doc/plugin/license-inventory.json
USER 10001:10001
EXPOSE 9001 3610/udp
ENTRYPOINT ["/app"]
