# Per-user Shelley over Tailscale: deployment and use

Design and rationale: [tailnet-proposal.md](tailnet-proposal.md).

Each opted-in UNIX user gets their own always-on Shelley, running as
them, at `https://shelley-<user>-<host>.<tailnet>.ts.net/`. Only the tailnet
user who enrolled it can open it, unless they share it.

## For the host administrator

### Prerequisites

- Linux with systemd (user managers and lingering). Verified on
  Ubuntu 24.04 / systemd 255.
- A tailnet with **MagicDNS** and **HTTPS certificates** enabled.
- Every UNIX user who opts in is also a member of that tailnet.
- Outbound internet from the host. The host's own `tailscaled`, if any,
  is not used and not modified.

### Install

```
apt install ./shelley_<ver>_linux_<arch>.deb ./shelley-tailnet_<ver>_linux_<arch>.deb
```

Do not install `shelley-system` on a shared host: it runs one Shelley for
the whole machine on port 8000. (Before the packages were split, `shelley`
itself did that. A machine that relies on it needs `shelley-system` from
now on.)

Nothing starts on install. Put shared model configuration in
`/etc/shelley.json`; it is world-readable, so any key in it is shared by
all users. Users can instead sign in to their own providers in the UI.

### Tailnet policy

The proxy already refuses everyone but the owner, so no policy change is
required to be safe. For defence in depth, restrict the network too.
Add this grant, and remove any broader grant that lets members reach each
other's devices (grants are additive, so one `* → *` rule undoes it):

```json
{ "src": ["autogroup:member"], "dst": ["autogroup:self"], "ip": ["tcp:443"] }
```

To let a user share at the network level as well, add a grant for that
one node:

```json
{ "src": ["bob@example.com"], "dst": ["<node ip>"], "ip": ["tcp:443"] }
```

Keep existing Tailscale SSH rules as they are.

### Things that are yours to watch

- **Device approval and quotas.** Each opted-in user adds one device. If
  the tailnet requires device approval, approve it once.
- **Key expiry.** User-owned nodes expire (180 days by default). The user
  logs in again; or disable expiry for the node in the admin console.
- **Offboarding.** `loginctl disable-linger <user>` stops their services at
  next logout; remove their node in the admin console.
- **Removed nodes.** `shelley-tailnet logout` expires a node but leaves it
  listed in the admin console until you delete it.
- **Scratch files.** Each user's Shelley keeps uploads, screenshots,
  downloads and job logs in `~/.cache/shelley` (mode 0700), and sets
  `TMPDIR` there for the commands it runs. Nothing clears it at reboot.
- **The host's own node.** Requests arriving from the host's Tailscale
  node are refused whoever owns it, because every local user can send
  traffic through it. Users open their Shelley from their own devices.
- **Upgrades.** `apt upgrade` is enough. A running Shelley restarts into
  the new binary when its user is idle; the package restarts each user's
  endpoint.

## For users

### Turn it on

```
$ shelley-tailnet enable
To authenticate, visit: https://login.tailscale.com/a/…
Serving https://shelley-alice-build1.example.ts.net/ (owner alice@example.com)
Login expires 2027-05-30
```

Open the login link and sign in **as yourself**: whoever signs in owns the
node and is the only one who can open it. After that it keeps running
across logouts and reboots; no need to stay logged in to the host.

### Day to day

```
shelley-tailnet status      # URL, owner, key expiry; shows a login link if one is needed
shelley-tailnet disable     # stop; keeps conversations and the tailnet identity
shelley-tailnet enable      # start again, same URL
shelley-tailnet logout      # stop, and give up the tailnet identity; enable then asks for a new login
journalctl --user -u shelley -u shelley-tailnet
```

Conversations live in `~/.local/state/shelley/shelley.db`. The `shelley`
command-line client talks to your own instance over
`~/.config/shelley/shelley.sock`.

### Share it

Add the person's tailnet login to `~/.config/shelley/tailnet-allow`, one
per line. Remove the line to unshare; it takes effect immediately.

```
bob@example.com
```

Anyone you list can run commands as you. If the tailnet policy is
restrictive, also ask the administrator for the per-node grant above.

### What is and is not private

- Private: your Shelley, its database, its sockets.
- Not private: any server the agent (or you) starts on `127.0.0.1` or
  `0.0.0.0`. Other users of the host can connect to it.

## Troubleshooting

| symptom | cause |
|---|---|
| `enable` waits after printing a login link | open the link; `shelley-tailnet status` prints it again |
| `enable` says the endpoint is not coming up | `journalctl --user -u shelley-tailnet`; usually MagicDNS or HTTPS certificates are off for the tailnet |
| Status says `NeedsMachineAuth` | an admin must approve the device |
| Browser: certificate error or name not found | HTTPS certificates or MagicDNS are off for the tailnet |
| `403 forbidden: this Shelley belongs to someone else` | you are signed in to Tailscale as someone else on that device; or ask the owner to add you |
| `403 forbidden: use a device of your own…` | you opened the URL from the shared host itself; its Tailscale node is shared by every local user, so it is always refused |
| `502` | Shelley is restarting; check `journalctl --user -u shelley` |
| `Failed to connect to bus` from `systemctl --user` | `export XDG_RUNTIME_DIR=/run/user/$(id -u)`; `shelley-tailnet` sets this itself |
| Link stopped working after months | node key expired; `shelley-tailnet status` shows a new login link |

## Acceptance checks

Run with two UNIX users who are two different tailnet users. Checked
boxes were verified on Ubuntu 24.04 with the packages installed from the
`.deb`s, on a tailnet whose policy lets every member reach every node.

- [x] Each enables; both serve concurrently; each node is owned by its user.
- [x] Each opens their own URL from their own device, including a terminal.
- [x] Neither can open the other's URL (403, or no connection under a
      restrictive policy).
- [x] On the host, neither can connect to the other's sockets or read
      their state directories.
- [x] Nothing but the Tailscale peer API listens on TCP, and ports other
      than 443 on the node are refused (the node is not a gateway to the
      host's loopback).
- [x] An allow-file entry admits exactly that user to exactly that
      instance; removing it revokes access.
- [x] Reboot: both come back with the same URL and no new login.
- [x] Package upgrade: both end up on the new version without user action.
- [x] Tailscale SSH to the host works before, while users are enabled, after
      a reboot, and after `disable` and `logout`.
- [x] A user arriving over Tailscale SSH can run `shelley-tailnet enable`.
- [x] From the host itself, no local user (root included) can open any
      user's URL, even one whose owner also owns the host's node.
