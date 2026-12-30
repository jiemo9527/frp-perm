FROM scratch
LABEL org.opencontainers.image.source="https://github.com/jiemo9527/frp-perm" \
      org.opencontainers.image.title="frp-perm" \
      org.opencontainers.image.licenses="Apache-2.0"
COPY --chmod=0555 lanfrps lanhealth /
COPY --chmod=0444 frpc-all.zip LICENSE /
USER 65532:65532
ENTRYPOINT ["/lanfrps", "-data", "/data"]
