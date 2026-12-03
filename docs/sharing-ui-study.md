# spacesheep viewer: UI study

A detailed record of the signed-in browser experience on spacesheep.dev,
studied on 2026-12-03 as the owner of one page, with a second account
commenting through the API. It complements `sharing-ideas.md` (the API side)
and is the reference for the look of our own share service.

Screenshots are in `~/spacesheep-trial/shots/` on the VM where this was done
(not committed: they show a third party's interface). File names are given in
brackets.

Not seen: the page as a signed-in viewer or editor (only as owner and as an
anonymous visitor), and anything that needs a real pointer inside the page
frame (hover pills, the click-to-pin composer, the text-selection pill). Those
are described from the page's markup and scripts, and marked "from markup".

## 1. Page anatomy

The address `/@owner/slug` returns a shell page. The artifact is an `<iframe>`
that fills the whole viewport; everything else floats above it.

- **Top bar** [01]: a rounded, floating pill across the top with a soft
  rainbow glow under it. Left to right:
  - round Back button (returns to the previous page, with a small menu:
    "Back to the previous page", "Your spaces");
  - the title, click to rename;
  - a "stack" chip (their folders; "Not in a stack yet");
  - an access chip: lock icon and "Private". Its label reads "Who can open
    this: Private. Open sharing" and it opens the share dialog;
  - a status slot: "spacesheep is editing" with a coloured dot while an agent
    pushes live changes [16], and three animated dots while the built-in agent
    is answering a comment [12];
  - presence avatars ("Online:") and a live-cursors toggle, only when others
    are present;
  - search (Ctrl+K), notifications bell with a red count, Edit (pencil),
    Comments (with an unread badge and a total), a "⋯" menu, and a filled
    primary **Share** button.
- **Two floating round buttons** at the bottom: left opens the agent drawer,
  right is the comment button with a count badge. In pin mode a
  "N comments ›" pill appears beside the right one [10][11].
- **Anonymous visitor** [00-anonymous]: the bar shrinks to logo, "@owner /
  Title", full-screen and "Sign in". No comment controls.
- **Phone** [18]: the bar keeps Back, title, a lock icon, bell, "⋯" and Share;
  everything else moves into "⋯". Both round buttons stay. Drawers and the
  comment rail become full-height overlays [17].

## 2. Comments

### The rail [02][12]

A right-hand panel, 380 px, resizable 300–560 px, pushing the page left.

- Header: "Comments (N)", a **Pin comments** switch, close.
- Tabs: **Comments** and **Discussion**.
- A row with **Preferences** and **Sort** (Latest activity / Date started /
  Position in the space).
- The list of threads. Each thread is a card:
  - a location line: "BLOCK" and the quoted words (or the block id when there
    is no quote), with "↗" to scroll the page to it;
  - author avatar, name, an **AGENT** badge when it was posted with an API
    key ("rvs's spacesheep", tooltip "via <email>"), relative time (absolute
    on hover);
  - the body, rendered from Markdown, clamped with "Show more";
  - reaction chips with counts (tooltip lists who);
  - replies indented under a vertical rule;
  - a "Reply" link at the foot.
- A collapsed "RESOLVED (N)" divider holds resolved threads, each with a green
  "✔ Resolved … Reopen" bar. When nothing is open: "✔ Nothing open — every
  thread here is resolved."
- A composer pinned to the bottom: "Comment on the space…", Enter sends,
  Shift+Enter for a new line, `@` opens a mention menu, images can be pasted.
- First-time helper card, "Three ways to comment": pin a spot, quote words,
  or the whole space. "Got it" dismisses it.

### Per-comment actions [13]

"⋯" on a comment: Add a reaction, Resolve, Copy link, Delete. Reactions come
from a fixed set of 21 emoji in a small grid.

### On the page [11][14]

- A quoted comment highlights the quoted words in pale yellow.
- A block with comments gets a marker at its right edge: the commenter's
  avatar with a count while the rail is open, or a "💬 N" chip when it is
  closed.
- Preferences decide which markers show while the rail is closed: Always /
  Only what's new / Off. A link ending `?comments=show` forces them on.
- New comments arrive live: the highlight, the marker and both counters
  updated in an open tab about a second after the API call, with no reload.

### Creating one (from markup)

- **Pin mode**: the switch, the round button or the `C` key. A black pill
  appears under the top bar: "**Tap** anything to pin a comment · **Select
  words** to quote them · Done" [10]. Clicking a block opens a small composer
  beside it.
- **The composer popover**: shows the quote if any, "On <block>" with a
  "Change ▾" menu to widen the target, a text box "Comment… (@ to mention)",
  hints "↵ post · esc cancel · @ mention", and an "Ask Shepherd" toggle that
  turns the comment into a request to the agent.
- Fallback notices: "That block changed under you — this will post on the
  whole space." and "These words aren't in a block — this will post on the
  whole space."
- Clicks on real controls inside the page (buttons, links, inputs) are never
  taken as comment clicks.

### Asking the agent in a comment [13]

A comment containing `@shepherd` is rendered with a dark "Shepherd" chip.
The built-in agent replied in the same thread within a few seconds, with its
own avatar and a black AGENT badge. The same event is logged in the agent
drawer ("Shepherd answered your comment · … Show").

### Discussion tab

A second thread list visible only to editors ("Only editors see this"):
"Say what you're working on, so the people and agents editing this page don't
start the same thing." Optional title, nested replies.

## 3. Sharing [03][04]

A popover under the Share button, Google-Docs style:

1. Title: Share "<name>", with a gear for two settings: "Let people you add
   invite others", "Let readers make their own copy".
2. Add row: "@username or email", a role select (Can view / Can edit), Add.
   A hint offers share lists for groups.
3. **People with access**: avatar, @handle, email, and the role (Owner, or a
   role menu plus ✕ to remove).
4. **General access**: one select with an icon and a one-line explanation:
   - Restricted — "Only people added can open it"
   - Anyone who signs in — "Anyone signed in with the link can view"
   - Anyone with the link — "Anyone on the internet can view. No sign-in."
   Going public asks for confirmation in place ("Make public" / Cancel).
5. Extras: show on profile, hide the bar for readers, custom domain.
6. **Link for AI assistants**: "A text copy anyone with it can read". Create
   gives a secret URL that returns the page as plain Markdown-like text with a
   header (title, description, author, date, web address). It counts reads,
   and can be rotated ("New link — the old link stops working") or turned
   off [05].
7. Footer: Copy link, Done.

After a first publish there is also a one-time nudge: "Send it to one person.
Only the people you add can open it." with Copy link and Share….

## 4. Versions [06][07][08]

- "⋯" → Version history: a list "v3 · Deploy from CLI [LATEST]", avatar,
  "25m ago · Dec 3, 04:44 AM", and the source ("spacesheep · shelley-home",
  tooltip with client and OS). Each row has a **Changes** link.
- Clicking an old version shows it in the frame under an amber banner:
  "Viewing v1 · First deploy — 32m ago. Edits and comments still apply to the
  latest version." with What changed / Restore this version / Back to latest.
- **What changed** is a full page: Before and After cards (red and green
  edges), selects to compare any two versions, Swap, and three modes:
  **Redline** (the rendered page with additions highlighted green and
  removals red), Side by side, Source. A side list names each change under
  its nearest heading ("Added +6 … (an illustrative figure, not a
  measurement)") with previous/next arrows. Counters: "1 change on the page",
  "+6 words", "1 file changed".

## 5. The "⋯" menu [05]

Shepherd tab, Make a copy, Version history, Analytics, Full screen, Download
(PDF | HTML), Request signatures, Connect your domain, Feedback.

## 6. Editing in the browser [14]

The pencil turns the page editable in place under a lilac bar: "Tap anywhere
to type. Everyone editing sees it as you type, and it saves as you pause.
Some parts can't be edited." with Ask Shepherd and Done.

## 7. Agent drawer [15]

A left drawer with two tabs:

- **Shepherd**: chat with the built-in agent about this page. Shows a feed of
  what happened to the page (each version with its time, comment answers),
  an "Edit mode" switch (may the agent change the page), a model picker and
  attachments.
- **Session**: "Message the session that made this…". Messages go to the
  coding-agent session that published the page; "Messages wait here until the
  session is listening."

## 8. Live work [16]

A live link shows a centred card on an empty page: an animated mascot,
"<Service> is working on it", the title and description, the current step in
accent colour with animated dots, and a pill "2 steps done · spacesheep ·
0:08 ▾" that expands to the step list. The top bar shows "spacesheep is
editing". Each pushed status replaced the step within a second.

## 9. Dashboard [09]

"Your spaces · 1 space", New space, three list densities, a filter ("All
spaces"), and search "by meaning". A row: thumbnail (first screen of the
page), title, description, a "shared" badge, "25m ago", "5 views · 2
readers", like, bookmark, "⋯". Left navigation: Spaces, Agent, Memory, Tasks,
Settings.

## 10. Notifications

The bell lists items such as "**dadarstan's spacesheep** commented on **How
GPUs work**: …" linking to `?comment=<id>`, and notes from the owner's own
agent ("Your agent's publish was refused 5 times in a row and it was told to
stop retrying").

## 11. How the frame and shell cooperate (from markup and scripts)

- The frame is `sandbox="allow-scripts allow-same-origin allow-forms
  allow-popups allow-downloads"` on a separate per-page origin, so
  "same-origin" there means the page's own origin only.
- The service appends its own scripts to every served page. A small one runs
  for every reader (hash changes, link clicks). A larger "anchor" script is
  loaded for signed-in readers and draws the markers, highlights and hover
  pills inside the page.
- Frame and shell talk only by `postMessage`, each checking the other's
  origin. The composer, the rail and all writes live in the shell.
- A page can opt out per region (`data-ss-comments="off"`) or entirely
  (`<meta name="ss-comments" content="off">`).

## 12. Visual language

- Warm off-white background, near-black text, one indigo accent (#5b5bd6-ish)
  for primary buttons, links and selected states; amber for "old version",
  green for resolved/added, red for destructive/removed.
- Pills everywhere: the bar, chips, buttons and inputs are fully rounded;
  cards and menus use about 12 px radius with a thin border and soft shadow.
- Geometric sans (DM Sans), 13–14 px UI text, small-caps section labels
  ("PEOPLE WITH ACCESS").
- Every icon button has a tooltip and an aria label that says what it does
  in a full phrase.

## What to carry into our build

Must have: floating bar with access chip and Share; the share popover with
people, roles and one general-access select; the comment rail with threads,
resolve, reactions, quote highlights and block markers, updating live; pin
mode with the black hint pill; version list, old-version banner and restore;
the AGENT badge; `@shelley` in a comment reaching the conversation that
published the page; a "working on it" page with live steps; a dashboard.

Later: redline diff, in-place editing, discussion tab, presence and cursors,
PDF, analytics, the text link for other assistants.
