FROM golang:1.26 AS builder
WORKDIR /app
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /arcticexpress ./cmd/server

FROM alpine:3.20 AS final
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /app
COPY --from=builder /arcticexpress .
EXPOSE 52296
ENTRYPOINT ["./arcticexpress"]
