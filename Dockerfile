FROM golang:1.27.2-bookworm AS source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY internal ./internal
COPY cmd ./cmd

FROM source AS build
RUN CGO_ENABLED=0 go build -p 2 -trimpath -o /out/ ./cmd/...

FROM scratch
WORKDIR /app
COPY --from=build /out/ /app/
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY migrations /app/migrations
USER 65532:65532
CMD ["/app/gateway"]
