FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/comment-service .

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/comment-service /comment-service
EXPOSE 8084
USER nonroot:nonroot
ENTRYPOINT ["/comment-service"]
