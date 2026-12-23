# Style

- No code comments. Use clear names and small functions instead. Only directives Go needs are allowed, such as `//go:build` and `//go:embed`.
- Format with `gofmt`.
- Prefer the standard library over new dependencies.
- Keep packages small and under `internal/`.
- Use table-driven tests where cases share a shape.
- Make up all test fixtures. Never commit real transcript content.

# Git

- Never commit straight to main. Use one branch and one pull request per piece of work.
- Keep each pull request to one topic, with a short description and test results.
- Squash merge, then delete the branch.
- Write the pull request title as a short imperative, such as "Add transcript parser". It becomes the commit on main.
