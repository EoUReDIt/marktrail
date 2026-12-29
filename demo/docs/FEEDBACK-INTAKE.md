# Marktrail v4.13 — Feedback / Bug-Report Intake (agent-message → CHG)

**Date:** 2026-12-26 · **Change:** CHG-031 · **Theme:** as a version-control
tool, Marktrail needs a way to open a bug report / feedback (like a PR
discussion) and have it become a tracked change.

---

## 1. The three intake paths (all → one CHG)

| # | Path | How it works |
|---|---|---|
| 1 | **agent-message (SAMP v1)** | An external agent (Claude, Cursor, an AI assistant, …) sends a message addressed to `marktrail` over the file-based SAMP protocol ([slima4/agent-message](https://github.com/slima4/agent-message) — append-only JSONL, no server/daemon). `marktrail feedback pull` reads the inbox and turns every addressed message into a CHG. |
| 2 | **no agent-message** | When the tool is missing, Marktrail still writes the CHG and asks the user to install it. The **first** yes/no answer is recorded (`feedbackAgentMessagePref`); on "no" Marktrail never re-prompts — it only reports the agent-message situation when the user next asks about agent / AI-agent bug reporting. |
| 3 | **direct (CLI / UI)** | `marktrail feedback open <text>` or the web UI's Feedback button → a CHG. |

## 2. What was built

### `internal/feedbackport` (new) — the SAMP reader
- `Status()` probes the agent-message wrapper (`~/.agent-message-cmd`), reports
  installed/version/path/messageDir; degrades to an install hint when missing.
- `PullInbox()` runs `inbox raw` from a temp dir whose `.agent-message` says
  `marktrail` (the wrapper filters the inbox to the **caller's** alias, so
  Marktrail must present itself as `marktrail`), parses the JSON lines, and
  keeps only messages addressed to `marktrail`. Bounded by a 15s timeout
  (the v4.9 hang-fix pattern).
- `parseInboxMessages()` is the unit-testable filter core.

### `internal/engine/feedback.go` (new) — the ledger side
- `CreateFeedbackChange()` is the single implementation behind all three paths:
  builds the title (first body line, SAMP `[thread:...]` prefix stripped), the
  provenance intent (source, sender, thread, message id), and the tags
  (`feedback`, `agent-message`/`cli`/`ui`, `from:<sender>`), then `StartChange`
  + a `feedback_opened` ledger event.
- `FeedbackAgentMessageCheck()` / `SetFeedbackAgentMessagePref()` implement the
  ask-once contract: `ShouldAsk` is true only when agent-message is missing
  AND no answer is recorded; the **first** answer wins (idempotent).
- `PullAgentMessageFeedback()` pulls the inbox and creates a CHG per message.

### `internal/cli/cli.go` — `marktrail feedback`
- `pull` (default) — read the inbox → CHGs.
- `status` — installed? + ask-once state + the prompt when it should ask.
- `answer <yes|no>` — record the first answer.
- `open <text>` — open a report directly (CLI path).

### `internal/server` — the UI path
- `/api/action` `feedback` (open a report) + `feedback-pull` (pull the inbox).
- `index.html`: a **Feedback** button in the project tools opens an inline form
  (textarea + "Send feedback" + "Pull agent-messages").

### `internal/bomport` — registry
- `agent-message` added to the known-dependencies registry (probed on PATH,
  agent/human install paths, in `marktrail deps` + the BOM report).

### `internal/types` — config
- `FeedbackAgentMessagePref` field records the first yes/no answer.

## 3. Context7 cross-reference (via MCPProxy)

- **Cobra** (`/spf13/cobra`): input flags / `RunE` patterns for a command that
  takes text and creates a record — informed the `feedback open <text>` shape.
- **SAMP v1 spec** (read from the installed clone's `SPEC.md`): the message
  schema (`id`/`ts`/`from`/`to`/`thread`/`body`), the content-addressed `id`,
  and the `[thread:...]` prefix rule (SAMP §4.1) — Marktrail strips a leading
  thread token so it never leaks into a CHG title.

## 4. Known issue surfaced (upstream, not Marktrail's)

The agent-message **`send`** path crashes on Windows Python:
`AttributeError: module 'os' has no attribute 'O_NOFOLLOW'` (POSIX-only flag in
`write()`). This is the `knownIssues.windows` note in the Odin Eyes registry —
the fix belongs upstream (do NOT patch the third-party clone). The
**read** path (`inbox`/`reply`) works, which is all Marktrail needs (it is a
reader, not a sender). Verified by writing a spec-valid SAMP message file
directly and pulling it: it became CHG-033 correctly.

## 5. Tests

- `internal/feedbackport/feedbackport_test.go` — 8 tests: recipient constant,
  status degrade, inbox degrade, install hint, message-dir resolution, and the
  `parseInboxMessages` filter (only `marktrail`-addressed survive; banners and
  other recipients dropped).
- `internal/engine/feedback_test.go` — 7 tests: CHG creation from each source
  (agent-message/CLI/UI) with correct tags + provenance, the ask-once contract
  (first answer wins, invalid rejected), the status shape, intent provenance,
  and the thread-prefix strip.

All pass; full suite green (~58s). Pipeline against CHG-031: all stages green
(quality advisory-skipped — cgc times out on the 9-file diff, handled correctly
per v4.12).

## 6. Live verification

```
> marktrail feedback status
agent-message: installed — agents can file feedback as CHGs via 'marktrail feedback pull'.

> marktrail feedback pull        (inbox empty)
No new agent-message feedback addressed to 'marktrail'.

> marktrail feedback open "test feedback from the CLI sweep"
Opened feedback CHG CHG-032: test feedback from the CLI sweep

> (a spec-valid SAMP message addressed to marktrail was placed in the inbox)
> marktrail feedback pull
Opened 1 feedback CHG(s) from the agent-message inbox:
  - CHG-033: ...
```

**Note:** CHG-032 and CHG-033 are test artifacts left in the ledger as evidence
the feature works (Marktrail is append-only; no delete). They are harmless
active entries.

## 7. How an agent files feedback

```bash
# An agent sends a message addressed to "marktrail" (SAMP v1):
echo "bug: <description>" | py -3 %USERPROFILE%\.agent-message-cmd send marktrail

# Marktrail (human or agent) pulls it into a CHG:
marktrail feedback pull
```

The CHG records the sender, thread, and message id as provenance, tagged
`feedback` + `agent-message` + `from:<sender>`.
