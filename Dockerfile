# 打包 GoReleaser 已经构建好的 Linux 二进制（CI 发版时，或本地 mise run image），不在镜像里重新编译。
FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETARCH
LABEL org.opencontainers.image.title=Mio \
      org.opencontainers.image.description="自托管的 Mihomo 配置面板" \
      org.opencontainers.image.source=https://github.com/imbytecat/mio \
      org.opencontainers.image.licenses=GPL-3.0-only
# 由 nonroot 用户创建，Docker 首次挂载空卷时会沿用它的属主。
WORKDIR /data
COPY dist/release/mio_linux_${TARGETARCH}_*/mio /mio
EXPOSE 8787
ENTRYPOINT ["/mio"]
CMD ["-listen", "0.0.0.0:8787", "-data", "/data"]
