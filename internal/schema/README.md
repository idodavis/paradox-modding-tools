# Updating the shipped dump backups and patch history

When a supported game ships a new patch, refresh the embedded console dump backups
(`internal/schema/shipped/*.gob`) and patch history (`internal/patch/shipped/*.gob`) with the
generator under `gen`.

## Steps

1. Start the updated game with its debug flag and run `script_docs` and `dump_data_types` in its
   in-game console so fresh dump files are written to its user folder.

2. Point `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` or `PMT_TEST_INSTALL_EU5` at the game's
   install root and run `go generate` inside `internal/schema`:

   ```sh
   PMT_TEST_INSTALL_CK3=/path/to/Crusader\ Kings\ III go generate ./internal/schema
   ```

   The generator prints the detected version, symbol and data-type counts, and any patch entry
   appended to `internal/patch/shipped/<game>.gob`.

3. Run the schema and patch tests to verify the re-encoded `.gob` files decode cleanly:

   ```sh
   go test -short ./internal/schema ./internal/patch
   ```
