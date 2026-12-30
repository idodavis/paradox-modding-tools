# Checking wiki refreshes against real Paradox Wikis

Run the live Paradox Wiki refresh check when changing `wiki_topics` in `internal/facts/pmt.yaml`,
HTML sanitization in `internal/markup`, or MediaWiki API queries in `services/wiki`.

## Running the wiki gate

1. Set `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` or `PMT_TEST_INSTALL_EU5` and run
   `TestRefreshInstalls` outside the offline sandbox:

   ```powershell
   go test -v -run TestRefreshInstalls ./services/wiki
   ```

   Inspect the logged count of modding pages and patch-note versions fetched for each game.
