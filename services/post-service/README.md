# post-service

Created by the developer portal (Golden Path).

## Run locally

```bash
cd services/post-service
PORT=8080 go run .
curl localhost:8080/health
```

## Deploy

Push your changes. Jenkins builds the image, commits its tag to
`deploy/values/post-service.yaml`, and Argo CD deploys it. Then open
http://post-service.localhost.

Without Jenkins: `./platform/build.sh post-service` builds and pushes by hand.
