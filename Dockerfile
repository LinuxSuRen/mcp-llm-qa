FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN case "$TARGETVARIANT" in v7) export GOARM=7 ;; esac; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /mcp-llm-qa .

FROM gcr.io/distroless/static:nonroot
ENV HOME=/tmp
COPY --from=build /mcp-llm-qa /mcp-llm-qa
EXPOSE 18100
ENTRYPOINT ["/mcp-llm-qa"]
CMD ["--listen=0.0.0.0:18100", "--data-dir=/data"]
