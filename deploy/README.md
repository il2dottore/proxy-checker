# Deploy notes

## TLS for the worker's data links (VPS A to VPS B)

The worker on VPS B reaches Postgres (5432) and Redis (6380) on VPS A across
the network. Both listeners accept TLS only, and the worker verifies the
server certificate against your own CA. Create a private CA and one server
certificate once:

    mkdir pki && cd pki          # outside the repository is better
    openssl req -x509 -newkey rsa:4096 -nodes -days 3650 -subj "/CN=proxyprobe data CA" \
      -keyout ca.key -out ca.crt
    openssl req -newkey rsa:2048 -nodes -subj "/CN=$APP_HOST" -keyout server.key -out server.csr
    printf 'subjectAltName=DNS:%s\n' "$APP_HOST" > san.ext   # or IP:1.2.3.4 for an address
    openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
      -days 825 -extfile san.ext -out server.crt
    mkdir -p /path/to/deploy/app/certs
    cp ca.crt server.crt server.key /path/to/deploy/app/certs/
    sudo chown 999:999 /path/to/deploy/app/certs/* && chmod 600 /path/to/deploy/app/certs/server.key

`APP_HOST` is the same name the worker uses. Keep `ca.key` in the pki
directory, off both servers. Copy only `ca.crt` to VPS B as
`deploy/worker/ca.crt` (mode 0644).

Postgres runs with `ssl=on`; the worker uses `sslmode=verify-full`. Redis
serves TLS on 6380 and the worker uses `rediss://` with `REDIS_CA_FILE`. The
api on VPS A keeps using Redis on its plain port, which is not published.
`deploy/app/certs/` holds private keys; never commit it.
