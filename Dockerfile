# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
    -o /out/fednow-lint-mcp ./cmd/fednow-lint-mcp \
    && mkdir /out/schemas

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/fednow-lint-mcp /usr/local/bin/fednow-lint-mcp
# Empty by default. Mount your XSD files here: -v /path/to/xsd:/schemas:ro
COPY --from=build /out/schemas /schemas
COPY LICENSE /LICENSE
COPY THIRD_PARTY_LICENSES /THIRD_PARTY_LICENSES
COPY internal/bundled/NOTICE /NOTICE
ENV FEDNOW_LINT_SCHEMAS=/schemas
ENTRYPOINT ["/usr/local/bin/fednow-lint-mcp"]
