FROM golang:1.22-alpine AS builder
WORKDIR /app/backend

# Install module deps
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy source
COPY backend/. .

RUN go build -o /api ./portal \
 && go install github.com/pressly/goose/v3/cmd/goose@v3.17.0

FROM alpine:3.20
WORKDIR /srv
COPY --from=builder /api /usr/local/bin/api
COPY --from=builder /go/bin/goose /usr/local/bin/goose
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["api"]
