FROM golang:1.27-alpine AS api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pm-api ./cmd/api

FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web ./
RUN npm run build

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tesseract-ocr tesseract-ocr-data-eng \
    && adduser -D -u 10001 app \
    && mkdir /data \
    && chown app:app /data
COPY --from=api /out/pm-api /usr/local/bin/pm-api
COPY --from=web /web/dist /srv/web
ENV PM_HTTP_ADDR=0.0.0.0:8080 \
    PM_STORAGE_DIR=/data \
    PM_WEB_DIR=/srv/web
USER app
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["pm-api"]
