# CLAUDE.md

@AGENTS.md

## Claude Code specifics

- `AGENTS.md` (imported above) is the single source of truth for stack, architecture and conventions. Update it there, not here, so other agents see the same rules.
- Work through [TODO.md](TODO.md) phase by phase. Tick `- [x]` items when done and add newly discovered work as unchecked items under the right phase.
- Run commands inside the Nix dev shell: `nix develop -c <cmd>` if the shell isn't already active.
- After editing SQL in `backend/internal/db/`, run `just gen` before building; never hand-edit `backend/internal/db/gen/`.
- Verify UI changes in a browser (`just dev`, open http://localhost:5173) before reporting them done; type-checking alone does not prove a feature works.
- Ask before: changing the stack, adding a heavy dependency (> ~50 KB gzipped on the frontend), changing the on-disk `notes/` layout, or editing a committed migration.
- The user writes in Serbian; reply in Serbian. Code, comments, commit messages and docs stay in English.

## Subagents (save context and tokens)

The user wants work split across subagents so the main conversation's context stays small. This is standing permission to spawn them without asking.

- Split a larger task into small, independent subtasks and give each to its own subagent. Run independent ones in parallel (several Agent calls in one message).
- Use `Explore` for broad searches across the codebase (where is X used, which files touch Y). Only its conclusion comes back, not the file dumps.
- Use `Plan` for designing a non-trivial change before writing code.
- Use `general-purpose` for self-contained implementation pieces, e.g. backend handler + tests in one agent, frontend component in another. Don't give two agents the same files to edit at the same time.
- Each prompt must stand alone: the goal, the relevant files and rules from `AGENTS.md`, what "done" means (`just lint`, `just test`), and ask for a short report (what changed, file paths, open issues), not full file contents.
- Don't delegate trivial work: a one-file edit, a single known lookup or a quick command is cheaper inline, since each subagent starts cold.
- The main agent stays the coordinator: it reviews what subagents report, checks their changes, ticks `TODO.md`, and does the final `just lint` / `just test` and browser check.
