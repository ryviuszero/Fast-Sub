# AI-Assisted Development Workflow

Fast Sub uses AI-assisted development, but generated changes still need normal engineering review and validation.

## Agent Context

Follow task-based routing in [`../AGENTS.md`](../AGENTS.md): start from `ui-docs/project-tracker.md` and the active spec, and load additional references (`README.md`, `current-status.md`, `go-docs/specs/`, `ui-docs/specs/`, `api/`) only when relevant to the current decision.

## Rules For Agent Changes

- Keep changes scoped to the requested task.
- Do not silently change CLI flags, JSON schemas, exit codes, daemon REST/SSE shapes, provider ids, model ids, worker schemas, or desktop IPC contracts.
- Update the hand-written contract before updating generated API/reference docs.
- Do not commit secrets, ready tokens, signed URLs, raw local paths, real media, model files, or unapproved benchmark output.
- Use fake/mock dependencies for automated tests unless the task explicitly asks for real provider or native runtime smoke.
- Respect dirty worktrees and do not revert unrelated user changes.
- Prefer doing implementation, privacy checks, and CI-equivalent validation on a feature branch. After the branch is green, squash or amend small fixups there, then fast-forward merge into `master`.
- Before pushing `master`, mirror the relevant CI gates locally. For Python changes this means `ruff format --check`, `ruff check`, `mypy`, and `pytest`, not only `pytest`.

## Review Expectations

Agent-produced PRs should include:

- Clear scope summary.
- Contract safety notes.
- Privacy/redaction notes.
- Validation commands or manual smoke evidence.
- Documentation updates when behavior, setup, or contracts change.

## Documentation Expectations

- Public user help belongs in `../help-docs/` and should be English.
- Internal planning belongs in `dev-docs/` and may be Chinese.
- API/reference docs belong in `api/` and should be English-first.
- Historical archive docs do not need bulk translation.
