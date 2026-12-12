# MinIO Manager

A small self-hosted web UI for managing one or more MinIO servers (including the
community edition, which no longer ships admin screens in its console). It talks to MinIO's
Admin API through the official Go SDKs (`madmin-go`, `minio-go`).

## Features

- **App accounts and multiple servers**: every account keeps its own list of MinIO servers
  with their credentials. The **overview** shows all servers at once (status, version,
  nodes/drives, users, buckets, usage), and a switcher in the header picks the server that
  all other screens work on.
- **Dashboard**: user, group, policy and bucket counts; storage usage; server and drive status.
- **Users**: create, enable/disable, change secret, delete; manage policies, groups and access keys.
- **Groups**: create, enable/disable, add/remove members, attach policies, delete.
- **Policies**: list built-in and custom policies, a JSON editor, a visual builder
  (buckets + prefix + read/write/list), and which users/groups use each policy.
- **Access keys** (service accounts): create for any user, with optional name,
  description, expiry and restricting policy. The secret is shown once. Enable/disable, edit, delete.
- **Buckets**: create (versioning, object locking, quota), delete (typed confirmation,
  optional force), versioning, hard quota, and anonymous access presets or a custom bucket policy.
- **Object browser**: browse folders, upload (with progress), download, create folders, delete.

## Security model

- You log in with an **app account** (username + password). The first account is created
  on first start with a **setup token**, which is printed in the logs (or set with `SETUP_TOKEN`).
  It becomes an app administrator, and administrators can add more accounts.
- Each account has its own servers. Nobody can see another account's servers, administrators included.
- MinIO **secret keys are encrypted at rest** (AES-256-GCM) with a per-account data key.
  That key is itself encrypted with a key derived from the account password (argon2id).
  Without the password, the data file is useless. The decrypted key exists only in server
  memory while you are logged in.
  - Changing your own password keeps your saved credentials.
  - **Forgot your password?** An administrator can reset it, but your saved secret keys
    cannot be recovered. You keep your servers and must enter the secret keys again.
- **Two-factor authentication (optional, or required by an administrator):**
  - **Passkeys** (Touch ID, Windows Hello, Android, iCloud Keychain, Google Password Manager,
    1Password, Bitwarden, YubiKey and others). A passkey that supports the WebAuthn **PRF**
    extension also allows **passwordless sign-in**: it unlocks the data key directly, so saved
    secrets stay encrypted. Other passkeys and security keys work as a second factor after the password.
  - **Authenticator app** (TOTP: Google/Microsoft Authenticator, Bitwarden, 1Password, ...).
  - **Recovery codes** (10 one-time codes), created with the first second factor.
  - The authenticator secret is encrypted with the account's data key; recovery codes are stored hashed.
  - Administrators can require 2FA for everyone and reset a user's 2FA (lost phone or key).
    A password reset by an administrator also removes the user's 2FA methods.
- Failed logins and second-factor attempts are rate-limited.
- The session cookie is HttpOnly and SameSite=Strict. Every state-changing request needs a custom
  header (CSRF protection). A strict Content-Security-Policy is set.
- On each server you can do exactly what the saved MinIO identity can do. Menu items the identity
  has no access to are hidden.
- Put it behind HTTPS (a reverse proxy) and set `COOKIE_SECURE=true` when exposing it.
- **Back up the `/data` volume**: it holds the accounts and the encrypted server list (`store.json`).

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `DATA_DIR` | `/data` | Where `store.json` (accounts, encrypted server credentials) is kept |
| `SETUP_TOKEN` | *(random, logged)* | Token needed to create the first account |
| `PUBLIC_URL` | *(page origin)* | Public address, e.g. `https://minio-manager.example.com`. Recommended behind a reverse proxy; passkeys are bound to this host name |
| `LISTEN_ADDR` | `:8080` | Listen address |
| `SESSION_TTL` | `8h` | Session lifetime |
| `COOKIE_SECURE` | `false` | Mark the session cookie `Secure` (enable behind HTTPS) |

Passkeys need HTTPS (or `localhost`) and are tied to the host name: passkeys created at one
address do not work at another.

MinIO servers are added in the UI under **Servers**. Use the URL of the **S3 API**,
not the console port (e.g. `https://s3.example.com` or `http://minio:9000`). A self-signed
certificate can be accepted per server.

## Run with Docker

The image is published on Docker Hub as [`burnacid/minio-manager`](https://hub.docker.com/r/burnacid/minio-manager)
for `linux/amd64` and `linux/arm64`.

```sh
docker run -d --name minio-manager -p 8080:8080 \
  -v minio-manager-data:/data \
  burnacid/minio-manager:latest
docker logs minio-manager 2>&1 | grep "setup token"
```

Or use [`docker-compose.yml`](docker-compose.yml): `docker compose up -d`.

Open http://localhost:8080, create the first account with the token, and add your servers.
If MinIO runs in the same compose project or Docker network, use the service name, e.g. `http://minio:9000`.

To build the image yourself instead: `docker build -t minio-manager .`

### Playground

`docker-compose.test.yml` starts two disposable MinIO servers plus the manager on
http://localhost:18081 (setup token `test-setup-token`). In the UI, add
`http://minio:9000` (`testadmin` / `testadmin-secret-123`) and
`http://minio2:9000` (`testadmin2` / `testadmin2-secret-456`):

```sh
docker compose -p mm-test -f docker-compose.test.yml up -d --build
docker compose -p mm-test -f docker-compose.test.yml down -v   # clean up
```

## Development

Requirements: Go 1.27+, Node 22+.

```sh
cd web && npm install && npm run build && cd ..   # builds web/dist (embedded into the binary)
go build -o bin/minio-manager ./cmd/minio-manager
DATA_DIR=./data ./bin/minio-manager
```

For frontend hot reload, run the Go server on :8080 and `npm run dev` in `web/`
(Vite proxies `/api` to :8080) and open http://localhost:5173.

Tests: `go test ./...` and `cd web && npm run typecheck`.

## Project layout

```
cmd/minio-manager/   entry point, configuration
internal/api/        JSON API: app accounts, servers, overview; per-server IAM, access keys, buckets, objects
internal/policy/     policy builder, anonymous-access presets, create-bucket scope (unit tested)
internal/session/    in-memory sessions and per-server client cache (unit tested)
internal/store/      JSON-file store for accounts and servers (unit tested)
internal/vault/      password hashing and secret encryption (unit tested)
web/                 React + Mantine single-page app, embedded with go:embed
```

## Releasing

1. Move the `[Unreleased]` entries in [CHANGELOG.md](CHANGELOG.md) to a new `## [1.2.3] - YYYY-MM-DD` section and commit.
2. Push a version tag. GitHub Actions builds the multi-platform image, pushes it to Docker Hub
   (`:1.2.3`, `:1.2`, `:1` and `:latest`) and creates a GitHub release with the changelog notes:

```sh
git tag v1.2.3
git push origin v1.2.3
```

The workflow needs two repository secrets: `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`
(a Docker Hub access token with *Read & Write* scope).

## License

MIT. See [LICENSE](LICENSE).
