FROM alpine:3
RUN apk add --no-cache dante-server
COPY sockd.conf /etc/sockd.conf
EXPOSE 1080
ENTRYPOINT ["sockd", "-f", "/etc/sockd.conf"]
