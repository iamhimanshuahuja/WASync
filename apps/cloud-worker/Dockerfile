# WASync cloud service + web app in one image.
# Build from the repository root:
#   docker build -f apps/cloud-worker/Dockerfile \
#     --build-arg VITE_SUPABASE_URL=https://<project>.supabase.co \
#     --build-arg VITE_SUPABASE_ANON_KEY=<anon key> -t wasync-cloud .
FROM node:22-alpine AS web
WORKDIR /src
COPY package.json package-lock.json ./
COPY apps/web/package.json apps/web/
COPY apps/superadmin/package.json apps/superadmin/
COPY packages ./packages
RUN npm ci
COPY apps/web apps/web
ARG VITE_SUPABASE_URL
ARG VITE_SUPABASE_ANON_KEY
RUN npm run build:cloud -w apps/web

FROM golang:1.26-alpine AS api
WORKDIR /src
COPY apps/local-app apps/local-app
COPY apps/cloud-worker apps/cloud-worker
WORKDIR /src/apps/cloud-worker
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /wasync-cloud ./cmd/wasync-cloud

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /wasync-cloud /wasync-cloud
COPY --from=web /src/apps/web/dist /web
ENV WASYNC_ADDR=:8080 WASYNC_WEB_DIR=/web
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/wasync-cloud"]
