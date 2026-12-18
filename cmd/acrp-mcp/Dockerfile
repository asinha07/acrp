# Container image for acrp-mcp, the buyer-side ACRP MCP server.
# Build from the repository root:
#   docker build -f cmd/acrp-mcp/Dockerfile -t acrp-mcp .
# Run (stdio):
#   docker run -i --rm -e ACRP_MERCHANT_URL=https://merchant.example -e ACRP_TOKEN=... acrp-mcp

FROM golang:1.22-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
ENV CGO_ENABLED=0 GOPROXY=${GOPROXY}
RUN apk add --no-cache git
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pkg ./pkg
COPY spec ./spec
COPY cmd ./cmd
RUN go build -trimpath -ldflags="-s -w" -o /out/acrp-mcp ./cmd/acrp-mcp

FROM gcr.io/distroless/static-debian12:nonroot
LABEL io.modelcontextprotocol.server.name="dev.acrp/acrp-mcp"
LABEL org.opencontainers.image.source="https://github.com/asinha07/acrp"
LABEL org.opencontainers.image.description="ACRP buyer-side MCP server: resolve problems with delivered orders"
LABEL org.opencontainers.image.licenses="Apache-2.0"
COPY --from=build /out/acrp-mcp /acrp-mcp
ENTRYPOINT ["/acrp-mcp"]
