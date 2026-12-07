# Replay 2: legacy-chip market research, ours against spacesheep

A market-research session (three requests, 17 subagents, a report that was
reframed after the owner's feedback) replayed on our share service (preview
Shelley, gpt-6.2-sol as in the original) and on spacesheep (Claude Code with
`/sheep`, as @rvs). The research was not re-run. Working files: `/tmp/replay2`.

| Step | Ours | Spacesheep |
|---|---|---|
| Report from the session after request 1 | `/present`: outline at 17 s, version 5 at 3.5 min. 1 question on the page. 11 source links. | 292 s, 4 versions. 4 questions on the page. No source links. $3.55. |
| Owner's real feedback ("you missed the point…") posted as a comment | Delivered by itself. Page reframed in 68 s, reply in under 2 min. The presenter did a few web lookups of its own. | Asked Claude to handle it: 220 s, $2.60. Not a fair run, see below. |
| Update after the follow-up research | 3 versions in 1 min 46 s. 24 source links. | 3 versions in 192 s, with a dated list of corrections. No links. $2.96. |
| Finished report folder (6 files), as is | Asked in the conversation: 62 s. Stored byte for byte. Lint named the site links that no longer lead anywhere. | 104 s, $1.50. Found the same dead links by inspection, and two data files the page never links. |

Spacesheep total: $10.61.

## What the fixes from replay 1 did

- **Sources:** worked. Our pages now carry links (11, then 24); spacesheep's carry none.
- **Asking:** partly. The presenter asked one question, pinned to the pilot section; Claude asked four.
- **Slug and description:** worked (`agentic-silicon-factory`).

## New findings on ours

1. **Feedback that needs research was answered without it.** The presenter reframed the page from the comment and a few web lookups and did not say that the market for the new framing had not been researched. The skill tells it to hand such things to the owner; it did not. The original session spent 41 minutes and five subagents on that question.
2. **A report cut out of a site loses its site links.** Lint reports them; nothing offers to turn them into full addresses.
3. **Questions the presenter asks can sit unanswered.** Its one question was still open at the end, with nothing but a notice to point at it.

## Flaws in this replay

- **One Claude run saw the future.** Handling the feedback, it found the finished report on disk, left there by the earlier as-is publish run, and used it. That step says nothing about how spacesheep copes without the research.
- **Hiding the CLI key handicapped Claude.** One of spacesheep's own skills needs the CLI and was skipped.
- **Only the final files were in the package.** The pages as they stood after requests 1 and 2 could not be published as they were.
- Each step ran once. Our side's model cost was not measured.

## Fixed afterwards

1. Research needs: `comment -research`, shown on the page and as a button in the conversation; the comment handed to a presenter says not to fill gaps with its own lookups.
2. Site links: `publish -base https://SITE` points them at the original site; lint says so.
3. Waiting questions: shown beside the comment button on the page and on the page's chip in the conversation.

## Checked afterwards (6 December)

- The update step's last turn ended in "LLM credits exhausted" 32 s after version 10. What it still meant to do cannot be recovered, so read "3 versions in 1 min 46 s" as a lower bound on the work, not a finished update. `check.sh` in the replay folder now flags such steps.
- With credits back, a comment asking for Europe and Japan (not in the research) was handled as intended: the presenter used no web search, added what the existing research supports, marked the sizing gap on the page (version 11) and filed a research need pinned to the new section.
