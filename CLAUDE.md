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
