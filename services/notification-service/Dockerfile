FROM golang:1.26-alpine AS build

WORKDIR /app
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o notification-service .

FROM alpine:3.20

WORKDIR /app
COPY --from=build /app/notification-service .
EXPOSE 8088
CMD ["./notification-service"]
