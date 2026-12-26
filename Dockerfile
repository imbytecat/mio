# 使用 GoReleaser 生成的 Linux 二进制文件构建镜像。
FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETARCH
LABEL org.opencontainers.image.title=Mio \
      org.opencontainers.image.description="自托管的 Mihomo 订阅转换与配置管理平台" \
      org.opencontainers.image.source=https://github.com/imbytecat/mio \
      org.opencontainers.image.licenses=GPL-3.0-only
# 由 nonroot 用户创建，Docker 首次挂载空卷时会沿用它的属主。
WORKDIR /data
ENV MIO_CONTAINER=1
COPY LICENSE dist/THIRD-PARTY-LICENSES.md /licenses/
COPY dist/release/mio_linux_${TARGETARCH}_*/mio /mio
EXPOSE 8787
ENTRYPOINT ["/mio"]
CMD ["-listen", "0.0.0.0:8787", "-data", "/data"]
