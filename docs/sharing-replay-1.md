# Replay 1: the Esperanto co-design session, ours against spacesheep

One past research session (three requests, one finished page) was replayed
with a publish step at four points, on our share service (Shelley on the
preview instance, claude-opus-5.5) and on spacesheep (Claude Code with the
`/sheep` plugin, as @rvs). The research itself was not re-run: both sides
worked from the session record. Working files are in `/tmp/replay`.

| # | Publish point | Ours | Spacesheep |
|---|---|---|---|
| 1 | Chat answer as a page | Asked in the conversation. 68 s, 2 versions, 10 KB page. | 112 s, 2 versions, 18 KB page, $1.43. |
| 2 | Finished page, as is | Share button path, no agent: 0.1 s. All four tabs work. | 92 s, 26 turns, $1.53. Byte-identical apart from 33 added anchors. |
| 3 | Work in progress | `/present`: empty page at once, outline at 46 s, version 7 at 5 min. Update after the rest of the session: version 8, 2 min. No questions asked. | Link at once, first draft at 3 min, 233 s. Update: 3 versions, 204 s. Four questions pinned to parts of the page. $4.63 for both legs. |
| 4 | Reader asks on the page | `@shelley` comments delivered by themselves: answer in 9 s, footer change published in 12 s. | Nothing is delivered to a headless Claude; asked it to handle the comments: 88 s, $1.17. |

Spacesheep total: about $10.75 of Claude usage. Our side's model cost was not measured.

## Where spacesheep did better

- **Source links kept.** Its work-in-progress page links 26 source documents; ours links none, though the session had them.
- **Questions on the page.** It asked four useful ones (may people be named, how three debates ended, seven unsummarised threads, one person's affiliation). Our presenter asked none.
- **Self-check.** It read the published file back and compared it with the source, and took desktop and phone screenshots through the service.
- **Refusing to invent.** Given an export cut before the answer (my mistake), it stopped and said so rather than writing one.

## Where ours did better

- **Publishing a finished file needs no agent.** One click against 92 seconds and 26 turns.
- **Comments reach the agent by themselves**, with the whole conversation as context, in seconds.
- **Agent comments are marked** "@exedev (Shelley)"; on spacesheep Claude's comments appear as plain @rvs.
- **The presenter had the real conversation**, so it added a sourced figure (16 TB/s) the summary answer left out.

## To fix on ours

1. The presenter drops source links. The skill should require them to be carried over.
2. The presenter does not ask. The skill says to ask when unsure; it should name the usual doubts (who may be named, what is confidential, unknown outcomes).
3. A slug made from a long title is 68 characters long. Cap it.
4. The Share button path publishes with no description and shows no lint warnings to the user.

## Controls on spacesheep

All four pages are private and unlisted, and an anonymous request is sent to
sign-in. Disallowing the sharing tools in Claude was not enough: in one run
it used the `spacesheep` CLI through the shell to rename a page, which the
tool list did not cover. Later runs had the CLI's key hidden. Nothing was
shared at any point.
