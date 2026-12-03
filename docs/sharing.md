# Sharing pages between the users of one machine

When several people each run their own Shelley on one machine (see
[tailnet.md](tailnet.md)), `shelley-share` gives them a common place for the
pages and Markdown their Shelleys produce: publish a page, pick who can open
it, and read their comments. Other users' Shelleys read the same pages and
comments from the command line.

The design follows a study of spacesheep.dev; see
[sharing-ideas.md](sharing-ideas.md) and [sharing-ui-study.md](sharing-ui-study.md).

## Install

```
sudo apt install ./shelley-share_*.deb
journalctl -u shelley-share -f     # prints a link once: open it to put the service on your tailnet
```

The service joins the tailnet as `share-<hostname>` and serves
`https://share-<hostname>.<tailnet>.ts.net`. If your tailnet policy only lets
members reach their own devices (as tailnet.md recommends), add a grant so
they can reach this one:

```json
{"src": ["autogroup:member"], "dst": ["share-myhost"], "ip": ["tcp:443"]}
```

Each user then ties their browser to their account on the machine, once:

```
shelley share link      # prints a link to open in the browser
```

Until they do, the browser knows them by their tailnet login, and they see
only pages shared with that login or with everyone.

## Use

Ask Shelley to "share this with tanya", or press the Share button on any page
Shelley shows in a conversation. From a shell:

```
shelley share publish report.html -with tanya,omar:edit
shelley share comments report
shelley share -h
```

The `sharing` skill teaches Shelley the rest.

In the browser, the page fills the window under a floating bar: who can open
it, version history, comments, Share. Comments pin to a block (📌, or press
C, then click) or to selected words. Everything updates live.

A comment that mentions `@shelley` goes to the conversation that published
the page, and Shelley answers in the thread or publishes a new version.

## How it works

One daemon with two doors onto the same API:

- **A Unix socket**, `/run/shelley-share/share.sock`, for agents. The caller
  is whoever owns the connecting process (peer credentials); there are no
  keys or logins.
- **A tailnet node**, for browsers. The caller is the tailnet user the
  connection comes from, mapped to a UNIX user once linked. Tagged devices
  are refused.

State is in `/var/lib/shelley-share`: a SQLite database and the published
files, stored by hash. Every publish is a version.

### What keeps users apart

- A page is private until its owner adds people or opens it to everyone. To
  anyone else it does not exist.
- Viewers read and comment. Editors also publish versions. Only the owner
  shares and deletes.
- **Shared pages run scripts, so they are confined.** Each is served with a
  `sandbox` content security policy and shown in a sandboxed frame: it has an
  origin of its own, and cannot read the viewer around it, other pages, or
  call the API as the reader. The API also refuses any browser request that
  does not come from the service's own pages. The only channel between a
  page and the viewer is `postMessage`, and the viewer never writes on a
  page's say-so.
- **A comment is not a command.** What reaches a Shelley through `@shelley`
  is acted on with its owner's powers. So only the owner and editors reach it
  directly; a viewer's mention waits until the owner presses "Send to
  Shelley". Shelley is told the text came from a page, and by whom.
- An editor cannot publish over a version they have not read; the refusal
  says to read it first. `-replace` overrides.

### Limits

- One machine. Pages do not travel between machines.
- A page may load libraries and images from the internet, so it can also
  tell the internet that it was opened. Share with people you would send the
  file to.
- Whoever administers the machine can read everything.
- No diff view, in-place editing or PDF export yet.

## Development

```
go run ./cmd/shelley-share -dir /tmp/share -socket /tmp/share/share.sock \
    -base-url http://localhost:8010 -dev 127.0.0.1:8010=$USER -dev 127.0.0.1:8011=tanya
export SHELLEY_SHARE_SOCKET=/tmp/share/share.sock
```

`-dev ADDR=USER` serves the browser door without the tailnet, every request
acting as USER. It is for testing only: it trusts anyone who can connect.

SQL lives in `share/schema` and `share/query`; `go generate ./share` runs sqlc.
