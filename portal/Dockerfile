# 1) build the React app
FROM node:22-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2) build the Go server with the app embedded
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
COPY --from=web /web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/portal .

# 3) small runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 portal && mkdir /data && chown portal /data
USER portal
COPY --from=build /out/portal /portal
ENV PORT=8080 DATA_DIR=/data
EXPOSE 8080
ENTRYPOINT ["/portal"]
