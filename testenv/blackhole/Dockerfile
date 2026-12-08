# Port 9000 accepts connections and never answers; port 9001 has no
# listener, so connections to it are refused.
FROM alpine:3
RUN apk add --no-cache socat
EXPOSE 9000
HEALTHCHECK --interval=1s --timeout=2s --retries=30 CMD nc -z 127.0.0.1 9000 || exit 1
ENTRYPOINT ["socat", "TCP-LISTEN:9000,fork,reuseaddr", "SYSTEM:sleep 3600"]
