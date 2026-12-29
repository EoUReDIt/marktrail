# ICM/ — Interpretable Context Methodology

Agent-context workspace for this project: the folder structure is
the architecture the agents work from (after icm-architect, MIT —
RinDig/icm-architect).

- `AGENTS.md` — the entry file: where an agent starts, what the
  project is, which stage to read next.
- `CONTEXT.md` — the project's context contract: scope, invariants
  and the check that proves the workspace is healthy.
- Numbered stage folders (e.g. `01_analysis/`) each carry their own
  `CONTEXT.md`: what goes in, what comes out, how it is checked.

An agent loads only the context it needs for the current stage —
less irrelevant context, better output. Build the actual workspace
with the icm-architect skill when you are ready; this folder is the
placeholder Marktrail scaffolds so the layout is well-shaped from
the start.
