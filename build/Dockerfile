FROM scratch
ARG TARGETARCH
ARG PIKO_VERSION=dev
LABEL org.opencontainers.image.title="Piko LAN Server" \
      org.opencontainers.image.version="${PIKO_VERSION}" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      local.piko.arch="${TARGETARCH}"
COPY linux-${TARGETARCH}/piko-server /app/piko-server
COPY linux-${TARGETARCH}/bin/ /app/bin/
COPY linux-${TARGETARCH}/licenses/ /app/licenses/
COPY linux-${TARGETARCH}/LICENSE /app/LICENSE
ENV PIKO_ADMIN_HOST=0.0.0.0
WORKDIR /data
EXPOSE 9527 9528
VOLUME ["/data"]
ENTRYPOINT ["/app/piko-server"]
CMD ["-data=/data", "-no-browser", "-admin-host=0.0.0.0"]
