# Chainguard's free images only publish latest tags, so each one is pinned by digest.
FROM cgr.dev/chainguard/node:latest-dev@sha256:dca4f15bfa9c04fd3051d969672408a1eacd9108de2f552f10cbb8e1ec7b9696 AS web
WORKDIR /app
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
ENV NEXT_TELEMETRY_DISABLED=1
RUN npm run build

FROM cgr.dev/chainguard/go:latest@sha256:aa1eb9a38526c7d6e3709296d843e28665745bc4ff996308097b808b16eca381 AS server
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server . && mkdir /out/data

FROM cgr.dev/chainguard/static:latest@sha256:9616212efb30553fb3426d2ce6dc82ff0c0199b209052683a76401331b654b80
COPY --from=server --chown=65532:65532 /out/data /data
COPY --from=server /out/server /usr/bin/server
COPY --from=web /app/dist /srv/web
ENV ALLOCWATCH_ADDR=0.0.0.0:8080 \
    ALLOCWATCH_DB=/data/allocwatch.db \
    ALLOCWATCH_STATIC=/srv/web
USER 65532
EXPOSE 8080
ENTRYPOINT ["/usr/bin/server"]
CMD ["serve"]
