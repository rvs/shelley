# The presenter: `/present`

A conversation can have a presenter: a second agent that keeps a
presentation of the conversation for people who were not in it, while the
conversation goes on with its own work.

    /present for the platform team; stress what we decided and why

starts it. Typing `/present` again, with or without a note, shows the
presenter what the conversation added since it last looked. The strip under
the header says whether the presenter is working and how far behind it is,
with Update and Open presenter.

## What Shelley does, and what it leaves alone

Shelley supplies only what cannot be done from outside it. It is built like
the `/btw` reader and shares its code.

| In Shelley | Because |
| --- | --- |
| A child conversation of kind `presenter`, detached like a `/btw` reader | It must not block the parent's turns or be cancelled with them, and it stays out of the conversation list |
| The parent handed over as a prepared reference in the presenter's system prompt, and on each update only what is new (`synced_pointer` in its conversation options) | Reading a long conversation through a tool costs far more and has to be done in pieces |
| `/present`, and the strip | They are Shelley's UI |

How to present, and where, is not Shelley's business. The presenter's first
message tells it to run `shelley skill cat presenting`, so a skill of that
name must be installed (`~/.config/agents/skills/presenting/SKILL.md`). The
one this was built with comes from the [spacecat](https://github.com/aifoundry-org/spacecat)
page service (`spacecat setup`).

| | `/btw` reader | presenter |
| --- | --- | --- |
| Lives | one question | as long as the conversation |
| Tools | none | all a worker has |
| System prompt | the reader's restrictions | the ordinary worker prompt |
| Sees of the parent | the reference, frozen | the reference, then what is new at each `/present` |
| Per conversation | many | one |

## The pieces

- `server/present.go`: `parsePresent`, `present` (start), `updatePresenter`,
  `GET /api/conversation/{id}/presenter` → `{presenter: {conversation_id,
  slug, working, behind} | null}`.
- `db/btw.go`: kind `presenter`, `PresenterIdentity`.
- `server/btw_service.go`: `formatParentReference` can give only the rows
  past a point.
- `ui/src/vue/components/PresenterStrip.vue`; `/present` in the composer is
  never queued.

## Limits

- An update is in the presenter's conversation once sent, whatever becomes
  of its turn. If the turn breaks off, Open presenter shows why and
  `/present carry on` resumes it.
- A presenter cannot have a presenter. A draft conversation cannot have one.
