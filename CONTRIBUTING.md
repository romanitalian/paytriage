# Contributing

paytriage is built in public. Work goes **issue → OpenSpec change → pull request**.

1. **Issue.** Every piece of work starts as an issue with one `type:`, one or more `area:` and one `priority:` label.
2. **OpenSpec.** A change in behaviour gets a proposal in `openspec/changes/<name>/` before code (issues labelled
   `spec: required`). Bug fixes, docs and tooling do not need one.
   `npx @fission-ai/openspec@2.2.0 validate --all --strict` must pass.
3. **Pull request.** Small, linked with `Closes #N`, with tests. A quality claim needs an eval run in the description.
4. **Archive.** When the change ships, archive it so its requirements move to `openspec/specs/`.

## Ground rules

- **Synthetic data only.** No real payment data, card numbers, customer data or anything from an employer, in
  code, issues, screenshots or logs.
- **$0.** Local models only. GitHub Actions: standard GitHub-hosted runners, which are free for public repositories;
  no larger runners, no paid apps, no stored artifacts.
- Run `make test lint` before pushing; `make test-db` needs `make up`.

## Labels

| Group | Labels | Meaning |
|---|---|---|
| `type:` | feature, bug, quality, security, performance, docs, chore | what kind of work |
| `area:` | chat, agent, retrieval, knowledge-base, eval, api, ui, observability, ci, community | where |
| `priority:` | p0, p1, p2 | p0 now, p1 next, p2 later |
| `size:` | s, m, l | under half a day, up to two days, more |
| `spec:` | required | needs an OpenSpec change first |
| `status:` | blocked, needs-decision | why it is not moving |
