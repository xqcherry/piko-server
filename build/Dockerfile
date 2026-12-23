FROM scratch
ARG PIKO_ARCH=amd64
ARG PIKO_VERSION=dev
LABEL org.opencontainers.image.title="Piko Server" \
      org.opencontainers.image.version="${PIKO_VERSION}" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      local.piko.arch="${PIKO_ARCH}"
COPY linux-${PIKO_ARCH}/piko-server /app/piko-server
COPY linux-${PIKO_ARCH}/bin/ /app/bin/
COPY linux-${PIKO_ARCH}/licenses/ /app/licenses/
COPY linux-${PIKO_ARCH}/LICENSE /app/LICENSE
ENV PIKO_ADMIN_HOST=0.0.0.0
WORKDIR /data
EXPOSE 9527 9528
VOLUME ["/data"]
ENTRYPOINT ["/app/piko-server"]
CMD ["-data=/data", "-no-browser", "-admin-host=0.0.0.0"]
