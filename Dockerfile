FROM alpine:3.21

ENV TZ=Asia/Shanghai

RUN apk add --no-cache ca-certificates tzdata \
  && adduser -D -u 10001 xhs

WORKDIR /opt/xhs

COPY xhs-backend /opt/xhs/xhs-backend

USER xhs
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1

ENTRYPOINT ["/opt/xhs/xhs-backend", "-config", "/opt/xhs/config.toml"]
