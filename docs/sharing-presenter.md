# The presenter: a subagent that keeps a presentation page

## What it is for

A research conversation is shared raw from time to time ("Share as a page").
When the research merits an explained page (narrative, charts, a series), a
long-running *presenter* child of that conversation maintains it. The
presenter also answers `@shelley` on that page. The research conversation is
not disturbed by presentation work.

## Decisions

The guiding idea is progressive disclosure: the page is where the work shows
and where it is discussed, from the first minute.

- The presenter's first command opens the page on the share service,
  empty, with a "working on it" status. The user watches it fill in.
- The presenter does not wait for approval. It publishes a skeleton as
  version 1, then a new version per section.
- What it is unsure of it asks as a comment pinned to the part in question,
  states its assumption and carries on. The owner is told of it, and what
  the owner or an editor answers in that thread reaches the presenter
  without naming `@shelley`.
- While the page is private to its owner the presenter publishes versions.
  Once it is shared with anyone else it saves drafts (the `draft` branch of
  the page's repository), which only a person can publish.
- Updates from the conversation are explicit, never on every turn. The UI
  shows how many messages behind the presenter is.
- A series is one page with several files, not several pages.
- Started by `/present INTENT`, or by "Make a presentation" in the Pages
  strip; an agent asked for a presentation points to `/present`.
- The presenter does not report to its parent and the parent does not wait
  for it.

## Built on /btw

The presenter reuses the `/btw` reader's machinery (`server/btw_reader.go`,
`server/btw_service.go`, `db/btw.go`):

| | `/btw` reader | presenter |
|---|---|---|
| Started by | `/btw QUESTION`, parsed by the server | `/present INTENT`, parsed by the server |
| Conversation kind | `btw_reader` | `presenter` |
| Sees the parent as | a frozen reference in its system prompt (30 recent messages) | the same (80 recent messages), and reads older ones from the database |
| Detached from the parent's turns | yes | yes |
| Tools | `bash`, `read_image`, browser; told to change nothing | all of a worker's tools; no `message_parent` |
| System prompt | the reader's restrictions | the ordinary worker prompt; its role comes from the `presenting` skill, which `spacecat setup` installs |
| How many | any number | one per conversation |
| Lifetime | one question and follow-ups | as long as the conversation |
| Later input | follow-up questions | `/present [NOTE]` again: a `<present_update>` message with what the parent added since, rendered by the same formatter |

So there is no handover turn in the research conversation and nothing is
uploaded from the UI: the presenter is given what the research agent's own
model saw. `synced_pointer` in the presenter's conversation options records
how far into the parent it has been shown.

## Mechanics

Shelley server (`server/present.go`):
- `/present` in a top-level conversation: `present()` creates the child with
  `CreateBtwReaderConversation` (kind `presenter`, no stored system prompt)
  and starts it on a brief: the conversation's name and id and the user's
  intent. The page (`<conversation>-presentation`) and its folder
  (`~/.cache/shelley/present/<id>/`) are the presenter's to make, as its
  skill says.
- `/present` when a presenter exists: `updatePresenter()` sends it the
  parent's messages past `synced_pointer` plus the note, and moves the
  pointer. Nothing new and no note is refused.
- `GET /api/conversation/{id}/pages`: the pages this conversation and its
  presenter published (`conversation_id` on the share service), and the
  presenter's conversation, whether it is working, and how far behind it is.
- Comments that mention `@shelley` on a page reach the conversation that
  published it, so the presenter's pages reach the presenter with no extra
  wiring.

spacecat (`draft.go` there):
- `spacecat publish … -draft` commits to `refs/heads/draft` and moves
  nothing else. Owner and editors see `draft` in the page's description and
  can open `/c/@owner/slug/draft/`; viewers cannot.
- `POST …/draft/publish` (a person only) commits the draft's tree on `main`
  through `accept`, takes the draft's title and description, and deletes the
  draft. `DELETE …/draft` discards it.
- The viewer shows "A draft is waiting" with Look at it, Publish and Discard;
  `?draft` in the address opens the draft at once.
- `GET /api/artifacts?conversation=ID,ID` lists a conversation's own pages.

UI: the `/present` command; `SharedPagesStrip.vue` under the conversation
header with a chip per page (version, open comments, "Review draft"), the
presenter's state, Update and Open presenter.

## What waits on the user

- **Questions.** A thread the presenter opened and no person has answered
  counts as waiting. The page shows "Shelley has N questions for you" beside
  the round comment button, and the conversation's strip shows the count on
  the page's chip.
- **Research.** A presenter only reads the conversation, so a comment that
  needs new facts is not its to answer. It changes the framing, marks on the
  page what is not yet researched, and files the need
  (`spacecat comment PAGE -research "…"`). The page shows it as "Needs
  research"; the strip shows a "Research: …" button that sends it to the main
  agent, once: it then reads "Research asked". After the research, Update
  brings the result to the presenter, which resolves the comment.
- **A presenter that stopped.** An update is in the presenter's
  conversation once sent, whatever becomes of its turn. If the turn breaks
  off, "Open presenter" shows why, and `/present carry on` resumes it. A
  comment it was working on says "Shelley could not answer" on the page.

## Not built yet

- Comments tied to one file of a series.
- A start button or dialog: the presenter is started by typing `/present`.

## What Shelley holds, and why

Only what cannot be done from outside it:

| In Shelley | Because |
| --- | --- |
| The child conversation of kind `presenter`, detached like a `/btw` reader | It must not block, or be cancelled with, the parent's turns, and should not clutter the conversation list |
| The parent handed over as a prepared reference, and only what is new on each update (`synced_pointer`) | Reading a long conversation through a tool costs far more and has to be done in pieces |
| `/present`, and the strip's presenter state with Update | They are Shelley's UI |

The page, the folder, the skill, comment delivery and failure reporting are
spacecat's (`spacecat setup`).
