# auth-service

Created by the developer portal (Golden Path).

## Run locally

```bash
cd services/auth-service
PORT=8080 go run .
curl localhost:8080/health
```

## Deploy

```bash
./platform/build.sh auth-service     # build the image and push it to the local registry
```

Argo CD deploys `deploy/apps/auth-service.yaml` on its own. Open
http://auth-service.localhost once it is Healthy, or pick another image
tag on the portal's Preview Builds page.
