FROM golang:1.25-alpine AS builder
WORKDIR /app/backend

# Install module deps and tools
COPY backend/go.mod backend/go.sum ./
RUN go mod download \
 && go install github.com/air-verse/air@latest

# Copy source
COPY backend/. .

RUN go build -o /compass ./compass/pins

FROM golang:1.25-alpine
WORKDIR /srv/src
COPY --from=builder /compass /usr/local/bin/compass
COPY --from=builder /go/bin/air /usr/local/bin/air
COPY --from=builder /app/backend /srv/src

ENV PORT=8083
EXPOSE 8083

CMD ["/usr/local/bin/compass"]
