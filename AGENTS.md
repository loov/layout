# Agent notes for layout

## Commit messages

Follow the Go project style.

```
layout: keep pinned edge labels at the origin

An edge label pinned at (0, 0) moved because layout treated the zero
vector as a missing position. Check whether the caller supplied a
position before placing the label automatically.

Fixes #12
```

- First line is `area: what changed`. Use `layout` for the root package,
  `hier` for `internal/hier`, and the package or command name elsewhere
  (`dot`, `svg`, `text`, `glay`, `testdiff`). Use `all:` for repo-wide
  changes.
- Start the summary with a lowercase imperative verb and omit the
  trailing period. Keep the whole line under about 70 characters.
- Leave a blank line, then the body. Wrap it at 72 columns.
- Explain what was wrong, how the change addresses it and anything a
  reviewer would otherwise have to dig for.
- Use full sentences. Plain text, no markdown headings, no bullet soup.
- Skip the body only when the summary says everything.
- Put references like `Fixes #12` or `Updates #12` at the end.
- No `Co-Authored-By` or other attribution trailers.

## Writing style

Apply these rules to code comments, documentation and commit messages.
Reread the prose before committing.

- Use plain verbs like "add", "fix", "remove" and "use". Avoid vague
  words like "enhance", "robust", "seamless", "leverage", "crucial",
  "comprehensive", "streamline", "ensure" and "delve".
- Back performance claims with measurements or drop the claim.
- Give readers information they can't get from the code or diff alone.
  Explain why a constraint matters in a comment, what callers can rely
  on in documentation and why a change was needed in a commit message.
- Start with the point. Cut filler like "This commit", "In order to"
  and "It is worth noting that".
- Keep lists short. Don't force three bullets when there is one reason.
- Use straight quotes. Avoid em dashes, bold, emoji and colons in prose.
  Keep the colon after the area in a commit subject.
- Prefer active voice. Write "reload clears the cache" instead of
  "the cache is invalidated".
- State what the code does. If a claim is untested, say so plainly.

If a sentence could describe any project, make it specific or cut it.

## Workflow

Format changed Go files with `gofmt`. Run `go vet ./...` and
`go test ./...` to check the code.

When a drawing changes intentionally, regenerate the golden files with
`go test -update .`. Run `go run ./internal/cmd/testdiff -n` to generate
a side-by-side comparison against HEAD. Check the affected drawings and
the per-graph scores in `testdata/diagnostics.txt` and
`testdata/diagnostics_text.txt`. A lower total can hide regressions on
individual graphs. Keep the updated fixtures with the change that
produced them.

Commit each change as soon as it is implemented and builds, one commit
per logical change.
