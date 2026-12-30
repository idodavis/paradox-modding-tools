# Inspecting an install index dump

When investigating how a change in `internal/facts`, `internal/engine/lang`, `internal/engine/schema` or
`internal/engine/index` alters occurrence counts or winner resolution across real installs, write a
deterministic dump before and after the change and diff the two outputs.

## Steps

1. Set `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` or `PMT_TEST_INSTALL_EU5` along with
   `PMT_TEST_DUMP_DIR` pointing at a scratch folder, then run `TestScanInstalls`:

   ```sh
   PMT_TEST_INSTALL_CK3=/path/to/Crusader\ Kings\ III PMT_TEST_DUMP_DIR=/tmp/pmt-before \
     go test -run TestScanInstalls ./internal/engine/index
   ```

   The test writes `<game>-schema.json` and `<game>-index.txt` into `PMT_TEST_DUMP_DIR`.

2. Apply your engine or YAML facts change and run `TestScanInstalls` into a second folder:

   ```sh
   PMT_TEST_INSTALL_CK3=/path/to/Crusader\ Kings\ III PMT_TEST_DUMP_DIR=/tmp/pmt-after \
     go test -run TestScanInstalls ./internal/engine/index
   ```

3. Compare the two folders with `git diff --no-index` to inspect every changed field or file hash:

   ```sh
   git diff --no-index /tmp/pmt-before /tmp/pmt-after
   ```
