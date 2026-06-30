FROM golang:1.25-alpine AS builder
WORKDIR /app/backend

# Install module deps and tools
COPY backend/go.mod backend/go.sum ./
RUN go mod download \
 && go install github.com/pressly/goose/v3/cmd/goose@v3.17.0 \
 && go install github.com/air-verse/air@latest

# Copy source
COPY backend/. .

RUN go build -o /api ./compass/portal

FROM golang:1.25-alpine
WORKDIR /srv/src
COPY --from=builder /api /usr/local/bin/api
COPY --from=builder /go/bin/goose /usr/local/bin/goose
COPY --from=builder /go/bin/air /usr/local/bin/air
COPY --from=builder /app/backend /srv/src
COPY infra/docker/portal/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]
