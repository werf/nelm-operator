# Cross-compile from the build platform instead of emulating the target one.
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /nelm-operator

COPY go.mod go.mod
COPY go.sum go.sum

RUN go mod download

COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/

RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -a -o manager cmd/main.go

# Nelm renders TypeScript charts with Node.js >= 26, which needs glibc, libstdc++ and libatomic,
# so the final image cannot be distroless/static.
FROM gcr.io/distroless/nodejs26-debian13:nonroot

ENV HOME=/tmp \
    NELM_NODE_BINARY_PATH=/nodejs/bin/node

WORKDIR /

COPY --from=builder /nelm-operator/manager .

USER 65532:65532

ENTRYPOINT ["/manager"]
