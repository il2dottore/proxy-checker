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

## Our own addresses (`SSRF_OWN_PREFIXES`)

Probes and proxy-list URL fetches refuse loopback, private and other special
ranges, but they cannot know which public addresses are ours. Set
`SSRF_OWN_PREFIXES` in `deploy/.env` to the public IPv4 and IPv6 addresses of
VPS A, VPS B and the echo host, as comma-separated CIDRs (a single address is
`/32` or `/128`; a whole IPv6 allocation can be its `/64`). Both
`deploy/app` and `deploy/worker` refuse to start without it.

This matters most on VPS B: the worker shares the host network and is the one
client VPS A's firewall admits to Postgres and Redis, so without the list a
submitted "proxy" pointing at VPS A would be dialled from inside that trust.
On VPS A it keeps the api's URL fetch away from the server's own public
address.

## Rate limits

`RATE_LIMIT_CHECKS_PER_HOUR`, `RATE_LIMIT_PROXIES_PER_DAY` and
`RATE_LIMIT_URL_FETCHES_PER_HOUR` limit each client of the api (IPv6 clients
are counted per /64). Rechecks count against the checks and proxies budgets
like new checks. They default to 0, which means unlimited.
