# Sharing pages: Shelley's side of spacecat

Publishing pages, comments on them, forms, versions and the viewer are
[spacecat](https://github.com/aifoundry-org/spacecat), a separate service
with one instance per host and its own repository, releases and package.
Shelley works without it. When its socket is there, Shelley offers sharing.

## The dependency, exactly

| Kind | What | Where it is pinned down |
| --- | --- | --- |
| Go import | `github.com/aifoundry-org/spacecat/client` only: standard library, about 200 lines. It is the socket, the calls and four wire types. | Package `sharing` is the only importer. `TestTheBoundary` there fails if another package imports spacecat, or if `sharing` builds in more than the client. |
| Go import, tests only | `spacecattest`, a real service for tests, through `sharing/sharingtest` | same test |
| Wire | spacecat's HTTP API over `/run/spacecat/spacecat.sock` (`SPACECAT_SOCKET` overrides), version sent with every request. `sharing/` has one method for each use. | spacecat's `API.md`; the service answers 426 to a client it no longer speaks to |
| Command | Agents run `spacecat …` (publish, comments, reply, guide and so on). Shelley itself never does. | The skills `sharing` and `presenting`, which `spacecat setup` installs |
| Environment | Shelley sets `SHELLEY_CONVERSATION_ID` for its tools; `spacecat publish` reads it to tie a page to the conversation | spacecat's `API.md` |

Nothing of spacecat is built into the `shelley` binary beyond the client,
and nothing of Shelley is imported by spacecat. Either can be upgraded
alone as long as the API number holds. To move to a newer spacecat:
`go get github.com/aifoundry-org/spacecat@vX` and run `go test ./sharing/...`.

## What is in this repository

| What | Where |
| --- | --- |
| Every call to the service | `sharing/` |
| Publishing a conversation from the Export page, the menu link to shared pages | `server/share.go` (HTTP for the UI), `ui/src/vue/composables/shareService.ts`, `ExportPage.vue`, `ChatOverflowMenu.vue` |
| Comments that mention `@shelley` delivered into the conversation, and how its turn ended reported back | Nothing here. Each user runs `spacecat setup` once: spacecat's `deliver` service posts comments with `shelley client chat`, and the `end-of-turn` hook reports how the turn went |
| Share button on a page shown in a conversation, the pages of a conversation, research needs handed on, notices to the user's channels | `server/share_pages.go`, `OutputIframeTool.vue`, `SharedPagesStrip.vue` |
| The presenter: `/present`, a child conversation that keeps a page | `server/present.go`; design in [sharing-presenter.md](sharing-presenter.md) |
| What the model knows | Nothing here: the `sharing` and `presenting` skills come from `spacecat setup` |
| A scripted page for tests | `llm/predictable` (`html: PATH` shows a page) |

Background that led here: [sharing-ideas.md](sharing-ideas.md),
[sharing-ui-study.md](sharing-ui-study.md), and two replays of real research
sessions ([1](sharing-replay-1.md), [2](sharing-replay-2.md)).
