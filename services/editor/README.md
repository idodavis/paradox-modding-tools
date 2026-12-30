# Checking editor diagnostics on real installs

Run the real-install diagnostic sweep over Crusader Kings III, Victoria 3 and Europa Universalis V
when changing check rows in `internal/facts/pmt.yaml` or how `services/editor` walks and judges
files.

## Running the install gate

1. Point `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and `PMT_TEST_INSTALL_EU5` at each game's
   install folder, then run `TestJudgeInstalls`:

   ```powershell
   go test -v -run TestJudgeInstalls ./services/editor
   ```

   Inspect the logged counts by check code and verify that `TestJudgeInstalls` passes with zero
   panics and zero forbidden vanilla diagnostics.

2. To sweep a local folder of mods against an install, set `PMT_TEST_MODS_CK3` (or `VIC3` / `EU5`)
   to the parent folder holding one subfolder per mod and run `TestSweepMods`:

   ```powershell
   go test -v -run TestSweepMods ./services/editor
   ```

   Review the first ten logged occurrences of each check code for false accusations before shipping
   a rule change.
