# Secure the VPS

Use this page to prepare the VPS so that the API's traffic and secrets meet [decision 0007](../decisions/0007-post-quantum-cryptography.md). The API isn't deployed yet: follow these steps when the VPS is set up.

The VPS opens no port. A Cloudflare Tunnel is the only way in:

1. A visitor reaches Cloudflare's edge over TLS 1.3 with a hybrid post-quantum key exchange (X25519MLKEM768), using Cloudflare's certificate.
2. `cloudflared` on the VPS holds an outbound connection to Cloudflare and brings the request in.
3. It hands the request to the API on `127.0.0.1:8080`, so this hop never leaves the machine.
4. The API reaches Postgres through a Unix socket.

The VPS holds no TLS certificate: the hop it serves never leaves the machine, and anyone who could read it would already control the VPS. What the VPS must protect is the tunnel's credentials and the API's secrets.

## Requirements

| Piece | Must have |
| --- | --- |
| Inbound traffic | None: the firewall drops every inbound connection, SSH included |
| Tunnel | QUIC with post-quantum key agreement required (`--post-quantum`), outbound to Cloudflare on port 7844 |
| Tunnel credentials | Readable only by the service; rotated if they leak, because they let anyone serve `api.ambar.page` |
| DNS | Only CNAMEs to the tunnel; no record anywhere points at the VPS's address |
| API | `ADDR=127.0.0.1:8080`, `TRUST_PROXY=true`, Go's TLS defaults, no `GODEBUG` |
| Postgres | Unix socket only (`listen_addresses = ''`) |
| Secrets | At least 32 random bytes each, in a file only root can read |
| SSH | Through the tunnel (Cloudflare Access), OpenSSH 10 or later, keys only |

## Set up the tunnel

1. In Cloudflare Zero Trust, create a named tunnel with two public hostnames, `api.ambar.page` and `media.ambar.page`, both pointing at `http://127.0.0.1:8080`.
2. Install `cloudflared` as a service and run the tunnel with post-quantum key agreement required. Without the flag it falls back to classical key exchange when post-quantum fails.

   ```sh
   cloudflared tunnel --protocol quic --post-quantum run <tunnel-name>
   ```

   Flags can change between releases; confirm them with `cloudflared tunnel run --help` for the installed version.
3. Allow outbound UDP and TCP on port 7844, which QUIC needs. Drop every inbound connection.
4. Keep the tunnel's credentials file or token readable only by the service user (mode `0600`).

## Set up the API service

1. Build the API from this repository. `go.mod` declares Go 1.26 or later, so every connection the API opens offers the hybrid post-quantum key exchanges. `TestTLSDefaultsArePostQuantum` keeps it that way.
2. Generate on the VPS, never on a laptop, every secret in `apps/api/.env.example` that Ambar creates itself (`AUTH_SECRET` and its siblings):

   ```sh
   openssl rand -base64 48
   ```

3. Put the variables in a file owned by root with mode `0600`, and load it from the service (`EnvironmentFile=` in systemd). Set `ADDR=127.0.0.1:8080` and `TRUST_PROXY=true`, so the client IP comes from `CF-Connecting-IP` and the rate limit counts each client apart. Don't set `GODEBUG`.
4. Point `DATABASE_URL` at Postgres's Unix socket (`host=/var/run/postgresql`) and set `listen_addresses = ''` in Postgres.

## Protect the machine

1. Choose a VPS whose volumes are encrypted at rest, or encrypt the data volume with LUKS.
2. Encrypt database backups with AES-256 or with a hybrid post-quantum recipient, never only to an X25519 or P-256 key.
3. Reach SSH through the tunnel with Cloudflare Access (`cloudflared access ssh`), with OpenSSH 10 or later, which uses `mlkem768x25519-sha256` key exchange by default. Turn off password login.
4. Keep the VPS provider's web console as the way in if the tunnel is down.

## Check it

1. From another machine, check that nothing answers on the VPS's address: `nc -vz -w 5 <vps-address> 22 80 443 5432 8080` must time out on every port.
2. On the VPS, `ss -tlnu` must list only `127.0.0.1` and `::1` addresses.
3. Check that the tunnel is connected in Cloudflare Zero Trust. With `--post-quantum` it can't connect any other way.
4. Request `https://api.ambar.page/healthz` and check that its log line's `client.address` is your IP, not `127.0.0.1`.
5. Check SSH: `ssh -v <host> exit 2>&1 | grep 'kex: algorithm'` must name `mlkem768x25519-sha256`.
