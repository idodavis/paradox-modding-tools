# Checking Health reports on real installs

Run the real-install Health report check over Crusader Kings III, Victoria 3 and Europa Universalis
V when changing `checks`, `severities`, `topics` or `winner_reasons` in `internal/facts/pmt.yaml`,
or when changing `services/health`.

## Running the install gate

1. Point `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and `PMT_TEST_INSTALL_EU5` at each game's
   install folder, then run the Health package tests without `-short`:

   ```powershell
   go test -v ./services/health
   ```

   Verify that all conflict, patch, language-coverage and error-log checks pass with zero unexpected
   diagnostics.
