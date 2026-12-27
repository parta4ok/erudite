# Agent Instructions

This project uses **bd** (beads) for issue tracking. Run `bd prime` for full workflow context.

> **Architecture in one line:** Issues live in a local Dolt database
> (`.beads/dolt/`); cross-machine sync uses `bd dolt push/pull` (a
> git-compatible protocol), stored under `refs/dolt/data` on your git
> remote — separate from `refs/heads/*` where your code lives.
> `.beads/issues.jsonl` is a passive export, not the wire protocol.
>
> See [sync-concepts](https://github.com/gastownhall/beads/blob/main/docs/core-concepts/sync-concepts.md)
> for the one-screen overview and anti-patterns (don't treat JSONL as the
> source of truth; don't `bd import` during normal operation; don't
> reach for third-party Dolt hosting before trying the default).

## Quick Reference

```bash
bd ready              # Find available work
bd show <id>          # View issue details
bd update <id> --claim  # Claim work atomically
bd close <id>         # Complete work
bd dolt push          # Push beads data to remote
```

## Non-Interactive Shell Commands

**ALWAYS use non-interactive flags** with file operations to avoid hanging on confirmation prompts.

Shell commands like `cp`, `mv`, and `rm` may be aliased to include `-i` (interactive) mode on some systems, causing the agent to hang indefinitely waiting for y/n input.

**Use these forms instead:**

```bash
# Force overwrite without prompting
cp -f source dest           # NOT: cp source dest
mv -f source dest           # NOT: mv source dest
rm -f file                  # NOT: rm file

# For recursive operations
rm -rf directory            # NOT: rm -r directory
cp -rf source dest          # NOT: cp -r source dest
```

**Other commands that may prompt:**

- `scp` - use `-o BatchMode=yes` for non-interactive
- `ssh` - use `-o BatchMode=yes` to fail instead of prompting
- `apt-get` - use `-y` flag
- `brew` - use `HOMEBREW_NO_AUTO_UPDATE=1` env var

<!-- BEGIN BEADS INTEGRATION v:1 profile:minimal hash:46cd31e7 -->

## Beads Issue Tracker

This project uses **bd (beads)** for issue tracking. Run `bd prime` to see full workflow context and commands.

### Quick Reference

```bash
bd ready              # Find available work
bd show <id>          # View issue details
bd update <id> --claim  # Claim work
bd close <id>         # Complete work
```

### Rules

- Use `bd` for ALL task tracking — do NOT use TodoWrite, TaskCreate, or markdown TODO lists
- Run `bd prime` for detailed command reference and session close protocol
- Use `bd remember` for persistent knowledge — do NOT use MEMORY.md files

**Architecture in one line:** issues live in a local Dolt DB; sync uses `refs/dolt/data` on your git remote; `.beads/issues.jsonl` is a passive export. See https://github.com/gastownhall/beads/blob/main/docs/core-concepts/sync-concepts.md for details and anti-patterns.

## Agent Context Profiles

The managed Beads block is task-tracking guidance, not permission to override repository, user, or orchestrator instructions.

- **Conservative (default)**: Use `bd` for task tracking. Do not run git commits, git pushes, or Dolt remote sync unless explicitly asked. At handoff, report changed files, validation, and suggested next commands.
- **Minimal**: Keep tool instruction files as pointers to `bd prime`; use the same conservative git policy unless active instructions say otherwise.
- **Team-maintainer**: Only when the repository explicitly opts in, agents may close beads, run quality gates, commit, and push as part of session close. A current "do not commit" or "do not push" instruction still wins.

## Session Completion

This protocol applies when ending a Beads implementation workflow. It is subordinate to explicit user, repository, and orchestrator instructions.

1. **File issues for remaining work** - Create beads for anything that needs follow-up
2. **Run quality gates** (if code changed) - Tests, linters, builds
3. **Update issue status** - Close finished work, update in-progress items
4. **Handle git/sync by active profile**:
    ```bash
    # Conservative/minimal/default: report status and proposed commands; wait for approval.
    git status

    # Team-maintainer opt-in only, unless current instructions forbid it:
    git pull --rebase
    bd dolt push
    git push
    git status
    ```
5. **Hand off** - Summarize changes, validation, issue status, and any blocked sync/commit/push step

**Critical rules:**

- Explicit user or orchestrator instructions override this Beads block.
- Do not commit or push without clear authority from the active profile or the current user request.
- If a required sync or push is blocked, stop and report the exact command and error.

<!-- END BEADS INTEGRATION -->

<!-- BEGIN PROJECT AGENT RULES (manually maintained) -->

# Project Agent Rules

## Roles

- Agents MAY write code autonomously within the approved spec and tasks.
- Confirm the task formulation with the user only when it is ambiguous.
- Navigation, review and diagnostics are always available to the user on request.

## Protected branches (categorical, no exceptions)

- NEVER commit to or push to `main` directly. Every change — code, configuration, documentation, OpenSpec artifacts, generated files, one-line fixes — goes through a branch and a PR. There is no "docs-only" or "harmless" carve-out.
- Before any commit or push, verify the current branch (`git branch --show-current`). Chain git commands with `&&` so a failed step stops the sequence instead of continuing on the wrong branch.
- The orchestrator merges a PR without asking the owner when two conditions hold: the reviewer's `approve` verdict posted on the PR, and a green required CI (Setup and Lint, Contracts, Build Services, L1 Tests, L2 Tests). The rule is the same for every PR — code, configuration, documents, contracts, OpenSpec artifacts, archives. `--admin` merges are forbidden. `approve` refers to the HEAD the reviewer saw: a commit after it means a re-check of the fix diff and a fresh verdict before the merge. The orchestrator reports every merge to the owner afterwards.

## Workflow: spec-driven

- Any behavior or contract change starts with an OpenSpec change (proposal → specs → design → tasks). Pure bugfixes with a reproduction may go without a change.
- OpenSpec owns WHAT (contracts, scenarios); beads (`bd`) owns execution (tasks, statuses, dependencies). Link them: bd task `external-ref: openspec:<change-id>`.
- Planning boundary: `propose` creates artifacts only; implementation is a separate step (`apply`); archive the change after merge.
- Definition of Done: `go build ./...` + unit tests + relevant tagged tests are green; spec scenarios are verified against the implementation; on contract changes `task proto` / `task swagger` are run and generated files committed — in CI the `contracts` job fails if generated files under `api/` drifted from sources; locally before the PR run `task contracts:tools` (once) and `task contracts:check`; documentation affected by the change is updated in the same PR. Never claim done without running the checks.
- If a requirement admits interpretations that affect behavior or contract: ask, do not assume.
- Spec = tests: for mechanical changes (renames, response codes) scenarios are not written in prose — the brief carries a contract table and the engineer writes tests against it.
- New dependencies (go.mod changes) require user approval with justification.
- Base images in the `FROM` lines of `dockerfile` and `toolkit/nats/migrations/dockerfile` are pinned to specific versions, without `latest` (the rule is about these two dockerfiles only, not about images referenced in `docker-compose.yml`). Update them periodically like other dependencies — a single edit in both files; after an update `task services:build`, L1 and L2 must be green.
- Changes outside the current epic (tooling, agent configuration, unrelated fixes) go through a separate bd task with its own PR. After it merges, actualize the epic working branch (merge or rebase) and continue the epic work.
- Remarks found along the way that are not part of the change's spec do not expand the epic: whoever noticed them files them as bugs in the bugs epic (`study_platform-50a`) with a priority P1/P2/P3 (criteria and order of work live in the epic). A change keeps only its spec, blocking review remarks on its own diff, and minimal pipeline unblocking (CI, stand). Bug batches run between epic tasks by priority; P1 at the nearest epic pause, not in the middle of a writing stage. A bug whose place is rewritten by the change's spec is closed by the engineer as absorbed — no separate task in the change.

## CI

- After every push, monitor CI state (`gh run list`, `gh run view`). On failure: read the failed logs promptly, diagnose the root cause, fix or report with a precise diagnosis. Never leave CI red without attention.

## Architecture (hexagonal, as implemented)

- Layers: `entities` → `cases` → `ports` / `adapters`. Ports are request entry points (HTTP/gRPC). Wiring lives in `pkg/application`.
- Cross-service generalizations go to `toolkit`; do not duplicate between services.
- Health port (`toolkit/pkg/port/health`): `GET /health/live` and `GET /health/ready` on a separate listener (not the business port), wired in each service's `pkg/application`; `/health/ready` checks the service's dependencies; container healthchecks and `up --wait` in compose wait for readiness.
- Import rules:
    - `entities`: stdlib, `github.com/pkg/errors`, and own `internal/entities` only.
    - `cases`: as `entities`, plus own `internal/cases` and `toolkit/pkg/tracer` (allowed exception: tracing is cross-cutting).
    - `ports` / `adapters`: may import `toolkit`.
    - Isolation: `port` must not import its `internal/adapter`; `adapter` must not import its `internal/port`.
- Architecture import rules are enforced by golangci-lint `depguard`; violations fail CI.
- Errors: sentinel errors in `entities/errors.go`, wrap with `pkg/errors` preserving the chain; no bare `fmt.Errorf` that breaks `errors.Is`.

## Design patterns

- Before implementing, analyze applicability of proven design patterns. Already used in the project: command, factory, options, chain of responsibility, state. Do not limit analysis to this list.
- Introducing a pattern not yet used in the project requires discussion and user approval. The decision is recorded in the change's `design.md`; the reviewer validates the design against that recorded decision (design review).

## Testing

- Coverage is not gated and is currently below target; it is measured with `go test -cover ./...`. The gate and the measured state belong to the `harden-tests` change.
- Tests belong to the task's engineer: he writes them before code in the same run; the reviewer checks their sufficiency. For mechanical changes the source is the brief's contract table.
- `ports`, `adapters`: happy path + main corner cases.
- Infrastructure adapters: build tag `KVS_TEST_L1`; integration tests: `KVS_TEST_L2`.

## Style

- Minimal comments, only for non-obvious "why".
- Prefer the simplest solution that satisfies the spec: no speculative abstractions, no premature generalization, no over-engineering. Complexity must be justified by requirements, not by imagined futures.
- Code volume stays minimal. When a diff grows beyond what the spec's scenarios need, the engineer gives a business-logic justification in the bd report — why the code appeared, whether the scenario was foreseen or planned within the epic, why it is needed; without it the reviewer does not approve. Improbable adversarial or concurrency scenarios are not designed for: the system is small and used co-operatively.
- Communication: Russian, concise. Commits: laconic lowercase short subject, body for semantic changes; never mix CI fixes with business changes; no agent attribution or trailers in commit messages.
- Branches named after the bd task: `user/<username>/<task-id>` (e.g. `user/nvmaslenko/oc5.3`, `user/nvmaslenko/p21`).

## Security

- Never read or print `.env` or any secrets; check diffs for secrets before committing.

## Tracker hygiene

- Start work with `bd claim` (+ heartbeat); in the multi-agent pipeline the orchestrator claims and holds the lease. Update status when done. Unit of work — one PR up to ~10 tasks (soft limit); larger work splits. One task = one branch = one PR.
- Coordination in bd is brief: stages `brief`, `build`, `review`, `await-merge`, `archive` via `bd set-state` (design review runs at `brief`; `await-merge` — approve is there, waiting for CI); control comment up to 5 lines; agents' reports are their own comments in bd.

## Multi-agent pipeline

Roles with isolated contexts, each defined in `.agents/roles/<role>.md` (mission, inputs, outputs, prohibitions, done criteria). The behavioral contract is the `agent-workflow` spec in `openspec/specs/`; the operating procedure is the `agent-team` skill.

- **Orchestrator** (`.agents/roles/orchestrator.md`): the owner's main session. Writes the task brief (10–20 lines, the engineer's step sequence not counted: outcome, constraints, contract table when the contract changes, for the engineer a strictly described step sequence, done criteria, artifact links, «architectural» mark for a new pattern, inter-service contract or new dependency); dispatches roles; keeps pipeline state in bd (claim; stages `brief`, `build`, `review`, `await-merge`, `archive`; control comment ≤ 5 lines); owns git mechanics — branch, checkpoint commits, push, PR, merging lane branches into the task branch before review; checks run budgets after the fact. Merges on the reviewer's `approve` and a green required CI without asking the owner (see Protected branches) and reports every merge afterwards. Names every agent by its role: a task description starts with the role name («Ревьюер — …», «Инженер — …»); the launch variant (research, writing, design review, fix verification, investigation) is stated in the description, not in the agent name.
- **Architect**: for an architectural brief — research (checks the brief's premises against the code and by experiments, decisions with alternatives, a memo in bd) and creates the whole change (proposal, spec deltas, design, tasks) strictly from the brief; answers the reviewer's design review. A pattern or dependency not yet used in the project needs the owner's approval, requested in a form the owner can study: the pattern itself, the problem it solves, alternatives, where it applies, its cost.
- **Engineer**: one run — follows the brief's step sequence (files, signatures, test names, expected result per step) and the code map (`.agents/CODE-MAP.md`), writes tests (red), then code (green), runs local gates, states the code volume with a justification where it grew, writes the result to bd himself (≤ 15 lines: what is done, scenario → test, what is not) and returns ≤ 5 lines to the orchestrator. Tests of the task belong to him.
- **Reviewer**: one agent, a strong model for all review. Design review (architectural brief, before any code, verdict in bd): independent review of spec and design, questions to the architect, a simpler alternative for every blocking remark; the build starts only after `approve`. Diff review (reads only the PR diff, the brief and the spec deltas — no independent reproduction; verdict on the PR): `approve` only when all of these hold — (1) scenario → test tracing for every spec delta from the brief; (2) code volume: every line beyond the spec's scenarios has the engineer's business-logic justification; (3) simplicity: no speculative abstractions, premature generalization, unused parameters; (4) architecture: import and layer rules; (5) affected documents updated in the same PR; (6) no secrets in the diff. Otherwise `request changes` with blocking remarks.
- **Auditor**: drift, obsolescence and refactoring; owner of documentation accuracy.
- **Strategist**: ad hoc for the owner's vector and backlog, outside the pipeline (task briefs are written by the orchestrator).
- **Tester**: defect and flake investigations — root cause, reproduction, a memo in bd (role `.agents/roles/tester.md`); not a pipeline stage.

Pipeline: brief → (architectural: design ⇄ design review; contract change: ◆ owner approves the spec) → build → review ⇄ fixes → merge (the reviewer's `approve` + a green required CI; the orchestrator merges and reports) → archive. Bugfixes and internal refactorings that change no contract go from the brief straight to build and PR; bugs with a reproduction are handled the same way, small ones batched into a single PR.

Owner approvals are a survey, not a document. The orchestrator splits the material into decisions: the primitive ones (they follow from a rule the owner already set, a technical detail, a consequence of a recommendation) are taken by default and listed in one line each; the rest are asked one decision per question — the thesis in plain words, 2–3 textual variants, the recommended one first. The owner does not have to open files; a link is an optional one-liner.

Operating rules:

- Write lanes: up to two independent groups run in parallel in separate worktrees (lane branches off the task's base branch); groups sharing files run in one lane; the orchestrator merges lane branches into the task branch before review.
- Context passes through artifacts and bd, never through chat history; the orchestrator recovers from bd after a session break.
- Every feedback loop is bounded (design review ≤ 3 rounds, review ≤ 3, fixes ≤ 3); at the limit the orchestrator escalates to the owner instead of looping.
- Documentation affected by a change (readme, docs, AGENTS.md, specs, roles and skills) is updated in the same PR and verified by the reviewer; `.agents/CODE-MAP.md` — whenever packages are added or moved.
- Run budgets are checked by the orchestrator after the fact: engineer ≤ 4M tokens, reviewer ≤ 3M (diff review ≤ 2M), investigation ≤ 8M; on exceeding — stop, a narrower brief or a split, the fact recorded in bd.
- Deferred: DevOps and on-call roles.

Coordination bus is bd: claims (by the orchestrator), `external-ref: openspec:<change-id>`, stages, checkpoints, verdicts. Gates: spec approval (human — only on contract changes), merge (the reviewer's `approve` + a green required CI; performed by the orchestrator), CI (required checks; branch protection requires green CI only).

Economy rules: narrow briefs; review the diff, not the codebase; fresh subagent per role instead of one long thread; repeat rounds in the same agent with the diff of fixes; tier models by task type — dispatch table in the agent-team skill (strong for research, review and investigations; light (GLM-5.3-Flash) for the engineer's build along a step sequence; reasoning level `high` for every role); tokens are a budget: split large writing stages into separate runs, no redundant self-verification.

<!-- END PROJECT AGENT RULES (manually maintained) -->
