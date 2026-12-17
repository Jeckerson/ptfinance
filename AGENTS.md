# ptfinance

Public Go packages for Portuguese business paperwork. Write everything as if anyone can read this repository, its
history and its CI logs.

## Rules

- **Nothing real, ever:** no real NIF, IBAN, invoice, name, amount or file, in code, tests, issues or commit messages.
  Tests draw their own files. `internal/guard` fails on a NIF that isn't one of its made-up ones, and on an IBAN.
- **A fixture is invented, not a real document with its numbers changed.** The guard can't see a shop, a town, a
  subscription, a fee or the days a statement runs: in a real file's copy they still say whose it is.
- **A package takes a file or a key and returns data.** What to do with it (matching, booking, warnings) belongs to the
  program that uses it. No settings read from the environment, no storage, no global state.
- **CI runs on GitHub's own runners only.** Never a self-hosted one: a pull request from anybody would run its code
  there.
- Files come from strangers: bound the size, the time and the memory before parsing, and give a child process no
  variable it doesn't need (`internal/poppler`). Time a parser on 1 MB of its worst text.
- A bank's reader returns `bank.Statement` and `bank`'s errors. It takes text, never a file, and refuses a statement
  whose balances don't add up. An error names the line and the amounts, not a description.
- Exported names and JSON names are the API. Breaking one needs a new minor version before v1, a major one after.
- Few dependencies: each one is a reason not to use the package.

## Working on it

`make check` runs what CI runs (Go, golangci-lint and poppler-utils must be installed). PR titles follow Conventional
Commits.
