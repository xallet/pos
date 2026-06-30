FROM golang:1.25-alpine AS build
WORKDIR /app/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/. .
RUN go build -o /figurate ./figurate

FROM alpine:3.19
WORKDIR /app
COPY --from=build /figurate /usr/local/bin/figurate
ENV PORT=3220
EXPOSE 3220
CMD ["figurate"]
