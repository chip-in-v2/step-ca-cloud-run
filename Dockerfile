ARG GO_VERSION=1.24
ARG STEP_CA_VERSION=0.28.4

FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
COPY cmd/cloud-run-gateway ./cmd/cloud-run-gateway
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w" \
    -o /out/cloud-run-gateway \
    ./cmd/cloud-run-gateway

FROM smallstep/step-ca:${STEP_CA_VERSION}

COPY --from=builder /out/cloud-run-gateway /usr/local/bin/cloud-run-gateway
COPY --chown=step:step step-ca/config /opt/step-ca/config
COPY --chown=step:step pki/root-ca.crt /opt/step-ca/certs/root-ca.crt
COPY --chown=step:step pki/intermediate-ca.crt /opt/step-ca/certs/intermediate-ca.crt
COPY --chown=step:step pki/x5c-root-ca.crt /opt/step-ca/certs/x5c-root-ca.crt

USER step
ENTRYPOINT []
CMD ["/usr/local/bin/cloud-run-gateway"]
