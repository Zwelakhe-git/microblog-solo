# media-service

Created by the developer portal (Golden Path).

## Run locally

```bash
cd services/media-service
PORT=8080 go run .
curl localhost:8080/health
```

## Deploy

Push your changes. Jenkins builds the image, commits its tag to
`deploy/values/media-service.yaml`, and Argo CD deploys it. Then open
http://media-service.localhost.

Without Jenkins: `./platform/build.sh media-service` builds and pushes by hand.
