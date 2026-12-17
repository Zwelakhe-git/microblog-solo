FROM golang:1.26-alpine AS build

WORKDIR /app
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o media-service .

FROM alpine:3.20

WORKDIR /app
COPY --from=build /app/media-service .
# временные файлы multipart-загрузки пишутся в /tmp
EXPOSE 8086
CMD ["./media-service"]
