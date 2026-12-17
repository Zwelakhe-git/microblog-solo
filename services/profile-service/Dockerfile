FROM golang:1.26-alpine as build

WORKDIR /app

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o microblog-service .

FROM alpine:latest as production

WORKDIR /app

COPY --from=build /app/microblog-service .

EXPOSE 8082

CMD ["./microblog-service"]
