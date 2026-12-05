# twtxter-web in a container: one static binary on a minimal image.
#   docker build -t twtxter-web -f deploy/Dockerfile .
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY internal/webui/ /src/internal/webui/
RUN npm run build

FROM golang:1.27-alpine AS go
WORKDIR /src
ENV CGO_ENABLED=0 GOWORK=off
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
RUN go build -trimpath -ldflags "-s -w" -o /twtxter-web ./cmd/twtxter-web

FROM alpine:3
# The publish hook runs under sh; git and ssh let it mirror feeds.
RUN apk add --no-cache ca-certificates git openssh-client && adduser -D -u 1000 pod
COPY --from=go /twtxter-web /usr/local/bin/twtxter-web
USER pod
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["twtxter-web"]
CMD ["serve", "-config", "/etc/twtxter-web.toml"]
