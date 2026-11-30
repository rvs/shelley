# Proposal: per-user Shelley on a shared host, reachable only over Tailscale

Status: proposal, backed by a spike (2026-11-30). Nothing here is implemented yet.
Companion: [tailnet.md](tailnet.md) (how it is deployed and used).

## Goal

On a shared Linux host, any local UNIX user can opt in to a Shelley that

- always runs, as their own UID, surviving logout and reboot;
- is reachable only at a tailnet HTTPS URL, and only by them, until they
  share it with named tailnet users;
- cannot be reached by other local users of the same host;
- needs no root, no change to the host's own `tailscaled` or Tailscale SSH,
  and no change to Shelley's code.

Non-goals: public exposure (Funnel), per-request authorization inside
Shelley, protection against root, macOS/launchd, exposing the dev servers
an agent starts.

## Design

```
owner's device ──tailnet──▶ shelley-tailnet (tsnet node, user-owned)   UID alice
                             │  TLS :443, owner check
                             ▼
                            /run/user/<uid>/shelley/web.sock  (0600 in 0700 dir)
                             ▼
                            shelley serve -listen-unix …               UID alice
```

Two `systemd --user` units per opted-in user:

| unit | runs | state |
|---|---|---|
| `shelley.service` | unmodified `shelley serve -listen-unix %t/shelley/web.sock` | `~/.local/state/shelley/` |
| `shelley-tailnet.service` | new `shelley-tailnet serve` (tsnet reverse proxy) | `~/.local/state/shelley-tailnet/` |

`shelley-tailnet` is a new, separate binary. It embeds `tsnet`, so each
user's Shelley is its own tailnet node, registered by and owned by the
tailnet user who completes the login. It terminates TLS with the node's
Tailscale certificate and proxies to the Unix socket.

Access is enforced twice:

1. **In the proxy (always on).** Every request is resolved with `WhoIs`.
   It is served only if the caller's tailnet user is the node's owner or is
   listed in the owner's allow file; tagged callers are refused. This holds
   whatever the tailnet policy says.
2. **In the tailnet policy (recommended).** An `autogroup:self` grant on
   `tcp:443`, so other users cannot even connect.

Local isolation comes from the filesystem: Shelley has no TCP listener, and
both sockets sit under `/run/user/<uid>` (0700).

## Why not the alternatives

The spike tried the zero-new-code route first: a per-user userspace
`tailscaled` plus `tailscale serve unix:…`. It fails three ways:

- Tailscale 1.98: `serve` rewrites `Host` to `localhost` for Unix targets.
  Shelley's terminal WebSocket then answers 403 (origin does not match
  host).
- Tailscale 1.104: setting a Unix-socket serve target is refused unless
  the caller is root or a sudo-capable operator.
- Any version: userspace `tailscaled` forwards every tailnet port it is
  not serving to the host's `127.0.0.1`. Through one user's node a peer
  reached the host's sshd and a loopback-only service.

Embedding tsnet in Shelley itself would work but changes Shelley; a
separate binary was preferred. One shared host node with a reverse proxy
cannot give per-user ownership.

## Spike evidence

Host: Ubuntu 24.04, systemd 255, Tailscale 1.98.8 (client) and tsnet from
tailscale.com v1.104.4. Two fresh UNIX users, enrolled by two different
tailnet users, on a tailnet whose policy lets every member reach every node.

| claim | result |
|---|---|
| User opts in with no root and no login session | `loginctl enable-linger` and `systemctl --user` worked from a session-less process with only `XDG_RUNTIME_DIR` set |
| Unmodified Shelley serves on a private socket | yes; socket 0600, directory 0700 |
| Other local user cannot connect | connection refused / permission denied on both sockets |
| Node is owned by the user who logs in | yes, untagged |
| Certificate | issued on first request (about 8 s), verifies |
| Non-owner is refused despite permissive policy | 403 from the proxy |
| Allow list admits a named user | 200 with the entry, 403 without |
| WebSocket, SSE, cross-origin protection | 101; streams; same-origin POST 201, foreign origin 403 |
| Real browser as owner, including terminal | works (checked by hand) |
| No loopback gateway | connection to port 22 on the node refused |
| Identity survives restart | yes; state directory reused without a new login |
| Shelley restarting | proxy answers 502, recovers by itself |
| Package upgrade reaches a running Shelley | Shelley notices the replaced binary when idle and exits; systemd restarts it |
| Cost | about 14 MB (Shelley) + 12 MB (proxy) idle per user |

Found and fixed during the spike: `BindsTo=` between the units stops the
proxy for good whenever Shelley restarts (the units must be independent);
`StateDirectory=` defaults to 0755 (set `StateDirectoryMode=0700`).

Not tested: users arriving over Tailscale SSH (the host's `tailscaled` was
not running), coexistence with a running system `tailscaled`, network-level
denial under an `autogroup:self`-only policy, node key expiry and
re-login, distributions other than Ubuntu 24.04.

## What gets built

### 1. `shelley-tailnet` binary

One Go `main`, about 300 lines, depending on `tailscale.com/tsnet` (the
module is already in `go.mod`). Subcommands:

- `serve` — what the unit runs. Flags: `-dir`, `-backend`. Hostname is
  `shelley-<user>-<host>`. Clears `TS_AUTHKEY` and friends from its
  environment so a node can never be registered by an inherited key.
  Proxy rules: keep `Host`; replace `X-Forwarded-*`; flush immediately;
  pass upgrades. Writes `%t/shelley-tailnet/status.json` (state, login
  URL when one is pending, URL, owner, key expiry) on every change.
  Exits non-zero if the backend socket is not owned by its own UID.
- `enable` — enable lingering, enable and start both units, print the
  login URL from the status file, wait, print the final URL and owner.
- `status` — print the status file; non-zero exit unless serving.
- `disable` — stop and disable both units; keeps state.
- `logout` — log the node out and delete `~/.local/state/shelley-tailnet`.

Allow file: `~/.config/shelley/tailnet-allow`, one tailnet login per line,
re-read when its mtime changes. Editing it is the only way to share.

### 2. Packaging

New files under `packaging/`:

- `systemd/user/shelley.service`, `systemd/user/shelley-tailnet.service`
  → `/usr/lib/systemd/user/`. Not enabled by the package.
- `scripts/` for the new package: on upgrade, `try-restart` the proxy in
  each running user manager (`systemctl --user -M <user>@`). Shelley needs
  nothing: it restarts itself.
- `doc/tailnet.md` → `/usr/share/doc/shelley-tailnet/`.

`shelley.service` (user):

```ini
[Service]
StateDirectory=shelley
StateDirectoryMode=0700
RuntimeDirectory=shelley
RuntimeDirectoryMode=0700
Environment=SHELLEY_SKIP_VERSION_CHECK=true
ExecStart=/usr/bin/shelley -config /etc/shelley.json -db %S/shelley/shelley.db serve -listen-unix %t/shelley/web.sock
Restart=always
[Install]
WantedBy=default.target
```

`shelley-tailnet.service` (user):

```ini
[Service]
StateDirectory=shelley-tailnet
StateDirectoryMode=0700
RuntimeDirectory=shelley-tailnet
RuntimeDirectoryMode=0700
ExecStart=/usr/bin/shelley-tailnet serve -dir %S/shelley-tailnet -backend %t/shelley/web.sock
Restart=always
[Install]
WantedBy=default.target
```

`.goreleaser.yml`: a second build (`shelley-tailnet`, linux only) and the
package split below.

### 3. Package split

Today's `.deb` creates a `shelley` system user and enables a service on
`:8000` on every interface. That is right for a single-tenant VM and wrong
for a shared host. Proposed:

| package | contents | for |
|---|---|---|
| `shelley` | `/usr/bin/shelley`, `/etc/shelley.json` | everyone |
| `shelley-system` | today's system units, service user, maintainer scripts | single-tenant VMs, the Docker image |
| `shelley-tailnet` | `shelley-tailnet`, the two user units, docs | shared hosts |

`shelley-system` and `shelley-tailnet` both depend on `shelley`. The
Dockerfile installs `shelley-system`.

## Security model

| threat | defence |
|---|---|
| Another tailnet user opens the URL | proxy owner check; `autogroup:self` grant if the policy has it |
| Another local user connects to the backend | no TCP listener; sockets under `/run/user/<uid>` (0700) |
| Another local user reads state, keys, database | state directories 0700, files 0600 |
| Node registered under the wrong identity | interactive login only; auth-key environment cleared |
| Forged identity or forwarding headers | proxy replaces them; Shelley does not trust them for access anyway |
| Cross-site request from the owner's browser | Shelley's existing cross-origin protection (verified through the proxy) |
| Root on the host | out of scope |

Residual risks, to be documented for users:

- Anything the agent binds to `127.0.0.1` is reachable by other local
  users. Shelley is private; what it launches is not.
- `/etc/shelley.json` is world-readable and shared. Keys placed in it are
  shared by every user on the host.
- A user who shares their Shelley gives the other person a shell as
  themselves.
- The tsnet node keeps one TCP listener on all interfaces (the Tailscale
  peer API). It drops connections from non-peers.

## Open decisions

1. **Where the proxy lives.** Recommended: `cmd/shelley-tailnet` in this
   repo, so one release builds and versions both. It does not touch the
   `shelley` binary. Alternative: its own repository.
2. **Package split** as above, or keep one package and stop enabling the
   system service on install.
3. **Who may opt in.** Recommended: any local user; the tailnet's device
   approval is the gate. Alternative: restrict execution of
   `shelley-tailnet` to a `shelley-users` group.
4. **UNIX user ↔ tailnet user mapping.** Optional admin file that makes
   the proxy refuse to serve when the node owner is not the expected
   tailnet user. Proposed for after the first release.

## Milestones

1. `cmd/shelley-tailnet`: `serve` with owner check, allow file, status
   file; unit tests for the access decision, header handling and socket
   ownership check.
2. `enable` / `status` / `disable` / `logout`; user units; package split;
   Dockerfile follows.
3. Verification on a shared host: the untested items above, plus the
   acceptance list in [tailnet.md](tailnet.md#acceptance-checks).
4. Admin mapping file; HTTP/2 on the tsnet listener if the UI needs it.
