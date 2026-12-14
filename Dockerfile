FROM ghcr.io/jdx/mise:2026.11.6-debian AS build
WORKDIR /src
COPY mise.toml ./
RUN mise trust && mise install

COPY go.mod go.sum ./
RUN mise exec -- go mod download
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
RUN mise run deps

COPY cmd/mio/ ./cmd/mio/
COPY internal/ ./internal/
COPY web/ ./web/
RUN mise run build

# Docker 首次挂载空卷时会沿用镜像中 /data 的属主和权限。
RUN install -d -m 0700 -o 65532 -g 65532 /runtime/data && \
    install -d -m 1777 /runtime/tmp

FROM scratch
COPY --from=build /runtime/ /
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /src/dist/mio /mio
COPY LICENSE /LICENSE
USER 65532:65532
EXPOSE 8787
ENTRYPOINT ["/mio"]
CMD ["-listen", "0.0.0.0:8787", "-data", "/data"]
