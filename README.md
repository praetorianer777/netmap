# netmap

Multi-layer network topology: discovery, configuration importers and an
interactive map, from optical and physical links through L2/L3 to overlays
(EVPN/VXLAN, SD-WAN) and cloud networks.

- Backend: Go
- Frontend: React, Tailwind CSS, React Flow

## Install

netmap is one executable for Linux on amd64 or arm64 that carries its web
interface; it needs no other files. Download it from the
[releases](https://github.com/praetorianer777/netmap/releases), check it and
make it executable:

```sh
arch=amd64   # or arm64
base=https://github.com/praetorianer777/netmap/releases/latest/download
curl -L -O "$base/netmap-linux-$arch" -O "$base/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
chmod +x "netmap-linux-$arch"
sudo mv "netmap-linux-$arch" /usr/local/bin/netmap
netmap --version
```

## Start

```sh
netmap
```

Then open <http://127.0.0.1:8080>. By default netmap listens on the
loopback address 127.0.0.1:8080 only, so other machines cannot reach it.
To serve the map to the network, name the address with `--listen`, for
example `netmap --listen 0.0.0.0:8080` for every interface or
`--listen 192.0.2.10:8080` for one.

netmap keeps the graph, its history and the node positions in a data folder,
`./data` relative to the directory it is started in, created if missing.
Choose another with `--data-dir /var/lib/netmap` or the environment variable
`NETMAP_DATA_DIR`; back up this folder to keep the map.

Its built-in node and link types are part of the executable. Your own type
definitions go into `./types`, or the folder named by `--types-dir` or
`NETMAP_TYPES_DIR`, and are reloaded when they change.

`netmap --help` lists every flag; `netmap --version` prints the version.

## Signing in

On the loopback address netmap asks nobody to sign in: only the local
machine can reach it. Web pages open in a browser on that machine cannot
change anything either: a change must come from netmap's own page and be
addressed to `localhost` or a loopback address, or netmap refuses it. When it listens on an address other machines can
reach, every request to the API needs a signed-in user, and netmap refuses
to start until the data folder holds at least one. Add a user with

```sh
netmap user add --data-dir /var/lib/netmap alice
```

which asks for the password twice without showing it (at least 12
characters; piped in, the first line of standard input is the password).
Users are kept in `users.json` in the data folder, readable by its owner
only, with their passwords hashed; a user added while netmap runs can sign
in at once. The web interface then shows a sign-in form, and a session
lasts 12 hours or until netmap restarts. When it ends, the sign-in form
shows again over the map, and signing in returns you to where you were.

Manage the users with the same command:

```sh
netmap user list     --data-dir /var/lib/netmap
netmap user password --data-dir /var/lib/netmap alice
netmap user remove   --data-dir /var/lib/netmap alice
```

`password` reads the new password like `add` does. Removing a user or
changing a password takes effect while netmap runs: that user's sessions
end with their next request.

Without a certificate netmap serves plain HTTP, so on the network the
password and the session cookie travel unencrypted. Give it a certificate
and its key, both PEM files, to serve HTTPS only:

```sh
netmap --listen 0.0.0.0:8443 --data-dir /var/lib/netmap \
  --tls-cert /etc/netmap/cert.pem --tls-key /etc/netmap/key.pem
```

The certificate file may hold the whole chain. netmap then refuses plain
HTTP on that address and marks the session cookie `Secure`. It reads the
files at start, so restart it after renewing the certificate.

## Build from source

Needs Go (the version in `go.mod`) and Node.js with npm.

```sh
scripts/build-release.sh v0.1.0-local dist
```

builds the web interface, then `dist/netmap-linux-amd64`,
`dist/netmap-linux-arm64` and `dist/SHA256SUMS`. A plain
`go build ./cmd/netmap` also works without Node.js, but then the executable
serves a placeholder page instead of the map; run `npm ci && npm run build`
in `web` first to embed the map (see `web/README.md`).

## Releases

Pushing a version tag such as `v0.1.0` runs `.github/workflows/release.yml`,
which tests, builds both executables with that version and publishes them
with their checksums as a GitHub release. A tag with a suffix, such as
`v0.1.0-rc1`, becomes a pre-release.

```sh
git tag -a v0.1.0 -m "netmap v0.1.0" && git push origin v0.1.0
```

## License

Apache License 2.0 with the Commons Clause (see `LICENSE`): free to use,
change and share, including inside companies, but not to sell, or to sell
hosting, consulting or support whose value comes mainly from netmap.
