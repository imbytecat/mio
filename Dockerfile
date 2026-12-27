# Packages the Linux binary that GoReleaser built.
FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETARCH
LABEL org.opencontainers.image.title=Mio \
      org.opencontainers.image.description="自托管的 Mihomo 订阅转换与配置管理平台" \
      org.opencontainers.image.source=https://github.com/imbytecat/mio \
      org.opencontainers.image.licenses=GPL-3.0-only
# Belongs to nonroot, and so does a new volume that is mounted here.
WORKDIR /data
ENV MIO_CONTAINER=1 MIO_LISTEN=0.0.0.0:8787 MIO_DATA=/data
COPY LICENSE dist/THIRD-PARTY-LICENSES.md /licenses/
COPY dist/release/mio_linux_${TARGETARCH}_*/mio /mio
EXPOSE 8787
ENTRYPOINT ["/mio"]
