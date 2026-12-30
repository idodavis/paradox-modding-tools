# Streaming shells to Code's Terminal panel

Each app window that displays the Terminal panel attaches to running shells over the Wails stream
`"terminal"`, backed by `internal/program`'s pseudo-terminal `Shell` and `Reader`.

## Inspecting a shell stream

1. Start the app in live-reload mode and open Code's Terminal panel:

   ```powershell
   task dev
   ```

   Opening a shell calls `Start` (or `Run`), emits `terminal:shell-started`, and opens the
   `"terminal"` stream with the shell's `ID`.

2. Pop the Terminal panel out to its own app window and close it back into Code to verify
   `SetScreen` and `program.Reader` replay the shell's newest output without losing or duplicating
   lines.
