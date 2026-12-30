# Testing git commands hermetically

`services/git` shells out to the machine's `git` binary through `internal/program` without reading
the user's global or system git config during tests.

## Running the git service tests

1. Ensure `git` is on your `PATH`, then run the package tests:

   ```powershell
   go test -v ./services/git
   ```

   Each test creates an isolated repository in `t.TempDir()` with `GIT_CONFIG_GLOBAL` and
   `GIT_CONFIG_SYSTEM` pointed at `os.DevNull`, verifying porcelain status, staged and `HEAD` file
   reads, line-diff hunks, refs and commit history.
