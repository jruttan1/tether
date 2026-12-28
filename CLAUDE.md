# Style

- No comments inside functions. Use clear names and small functions instead.
- Put a one-line doc comment on each package and exported name. Directives Go needs, such as `//go:build` and `//go:embed`, are fine.
- Format with `gofmt`.
- Prefer the standard library over new dependencies.
- Keep packages small and under `internal/`.
- Use table-driven tests where cases share a shape.
- Make up all test fixtures. Never commit real transcript content.

# Git

- Commit a small change that fits in one commit straight to main, without a pull request.
- Use one branch and one pull request for bigger work. Group related parts together, with one commit per part and a short description.
- Squash merge, then delete the branch.
- Write the pull request title as a short imperative, such as "Add transcript parser". It becomes the commit on main.
