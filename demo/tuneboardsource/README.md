# An app without a settings page, and tuneboard for it

The app serves only the API of its settings (`t.API()`); the page is in
[tuneboard](https://github.com/nikulex/tuneboard).

## The app

From the root of the repository:

```
TUNEBOARD_TOKEN=secret go run ./demo/tuneboardsource
```

Its API is at http://127.0.0.1:6859/tunables.

| flag | default | |
|---|---|---|
| `-addr` | `127.0.0.1:6859` | the address to serve on |
| `-file` | `gotunables-tuneboardsource.json` in the temporary directory | the file the settings are kept in |

## tuneboard

Node 22.13 or later and bun:

```
git clone https://github.com/nikulex/tuneboard
cd tuneboard
cp .env.example .env
```

Fill in `.env`:

- `TUNEBOARD_ADMIN_PASSWORD`
- `NEXTAUTH_SECRET`: `openssl rand -base64 32`
- `TUNEBOARD_TOKEN`: the one the app is given
- `NEXTAUTH_URL`: the address people open

```
bun install
bun run build
bun run start
```

Open http://127.0.0.1:6767/, sign in as the administrator, press **Add source** and paste
http://127.0.0.1:6859/tunables.

tuneboard listens on 127.0.0.1: to reach it from elsewhere, put it behind a proxy, and keep it behind a VPN.
