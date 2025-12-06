FROM golang:1.25-alpine AS build
WORKDIR /app/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/. .
RUN go build -o /websocket ./relay

FROM alpine:3.19
WORKDIR /app
COPY --from=build /websocket /usr/local/bin/websocket
EXPOSE 4000
CMD ["websocket"]
