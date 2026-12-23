FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/forum-api ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=build /out/forum-api /app/forum-api
COPY migrations /app/migrations
ENV LISTEN_ADDR=:8080
EXPOSE 8080
CMD ["/app/forum-api"]
