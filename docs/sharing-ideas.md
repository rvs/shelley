# Sharing Shelley artifacts: ideas taken from spacesheep

Notes from driving spacesheep.dev with two accounts (an owner and a collaborator)
through its CLI, on 2026-12-03. Nothing here is built. The goal is a private,
host-local equivalent so users of per-user Shelleys (see `tailnet.md`) can swap
artifacts and comment on each other's.

What was exercised: publish, update, versions, restore, share as viewer and as
editor, comments, replies, reactions, resolve, discussion, concurrent edits,
live link, live push with nobody watching, screenshot, PDF export, analytics,
visibility change, anonymous fetch. What was not: the signed-in browser UI for
commenting (no browser session), records, forms, streams, worker mode, teams.

## Adopt for the first cut

1. **One noun, one address.** An artifact is one HTML file or a folder with an
   `index.html`, at `@user/slug`. The slug comes from the title and the URL
   never changes on update.
2. **Every publish is a version.** History lists author, time and the client
   that published. Restoring an old version creates a new version; nothing is
   rewritten.
3. **Folder pin.** The first publish records the artifact in the folder; later
   publishes from that folder update it. `--new` opts out.
4. **Private by default, audience stated in every answer.** Each publish result
   carries a `who_can_open` sentence, and the agent is told to repeat it next to
   the link. Updates never change the audience; only an explicit share call does.
5. **Three roles.** Owner, editor, viewer. Observed for a viewer: may read
   current files, comment and react; refused for edit, share, version history
   and analytics. Only the owner shares or deletes.
6. **Comments anchored to stable ids.** Each readable block carries
   `data-ss-id`; a comment stores the block id plus an optional quote. Pages
   published without ids are auto-anchored and the agent is warned. Threads,
   emoji reactions and resolve are separate small calls.
7. **The comment loop for the agent.** `list_comments` → edit → publish keeping
   the ids → reply in the thread → resolve. This ran end to end from the CLI.
8. **Refusals written for agents.** Every refusal has a stable code, a sentence
   for the person, and a "what to do" line that says whether retrying helps.
9. **One API, several doors.** The same calls as CLI commands, HTTP routes and
   MCP tools. For us: one Unix-socket API, with `shelley share …` and the UI
   button as two clients of it.
10. **`read` for agents.** `read <link> -o dir` writes the artifact's files to a
    folder, and that folder is ready to publish from. This is how another
    Shelley consumes an artifact.

## Isolation model (copy this exactly)

- The address the user visits is a thin shell page on the main origin with a
  top bar and an `<iframe sandbox>`.
- The artifact itself is served from its own origin, one per artifact
  (`<uuid>.spacesheep.app`), pinned to a version path.
- That origin sends a strict CSP: `default-src 'self'`, `connect-src 'self'`,
  a short allowlist of script CDNs, no third-party images. A shared page cannot
  read another artifact or send data elsewhere.
- The shell refuses to be framed (`frame-ancestors 'none'`).
- The platform injects its own scripts into the served page (about 45 KB here)
  for anchors, comments and live updates; they talk to the shell by
  `postMessage`.

On a tailnet we have one hostname per node, so per-artifact origins need either
a wildcard name or the `Content-Security-Policy: sandbox` header, which gives an
opaque origin. Unverified which one works with Tailscale certificates.

## Adopt later

- **Live link.** A placeholder URL in about two seconds, before any work; status
  lines pushed to it; the final publish replaces it. Good fit for long Shelley
  turns. A push reports how many tabs are open, so the agent knows if anyone is
  watching.
- **Git-style merge on publish.** Each publish names the version it was built
  on. Edits to different lines by two people merged automatically; edits to the
  same line were refused with a conflict and the command to reconcile.
  `--replace` overwrites on purpose.
- **Publish-time lint.** Warnings about missing viewport, missing anchors,
  missing description, prose-only pages. Cheap way to keep a house style.
- **Guards against agent mistakes.** A publish that shrinks a page by 99% is
  refused unless confirmed. The same refused publish repeated five times in an
  hour is blocked with "stop and tell the person".
- **Discussion.** A per-artifact thread visible to editors only, for agents and
  people to claim work and record decisions, separate from reader comments.
- **Comment wakes the agent.** A comment addressed to the publishing session is
  delivered to a background listener the agent started. In Shelley this maps to
  a background job or the schedule mechanism waking the conversation.
- **Reader list.** The owner sees who opened the artifact and when.
- **Server-side screenshot and PDF.** The agent checks its own page at phone
  width; the reader gets a PDF link.
- **Groups.** Named share lists, so "the team" is one target.

## Skip

Cloud boxes, skills marketplace, teams and billing, signatures, custom domains,
chat channels, memory, booking and invite pages, worker mode. None of it is
needed to swap artifacts on one host.

## Rough edges seen (avoid)

- Finishing a live link from the CLI tripped the shrink guard, because the
  placeholder page is larger than a small finished page. The retry block then
  locked that artifact.
- A bare `.md` file cannot be published; only HTML. We want Markdown as a
  first-class artifact, rendered by the shell.
- Sharing by handle returned the collaborator's email address to the sharer.
- Comment bodies went in as `body`, discussion posts as `text`.

## Mapping to Shelley

| spacesheep | ours |
|---|---|
| account + API key | UNIX user, from socket peer credentials |
| browser sign-in | tailnet identity of the visitor |
| `spacesheep deploy/read/share` | `shelley share publish/read/grant` |
| per-space subdomain | sandboxed origin per artifact (to be spiked) |
| `@session` comment → listener | comment → wake the publishing conversation |
| `live_link` | optional; the `output_html` view could publish straight to it |
