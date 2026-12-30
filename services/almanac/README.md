# Checking Almanac canvases on real installs

Run the real-install Almanac sweep over Crusader Kings III, Victoria 3 and Europa Universalis V
when changing `relations`, `pictures`, `firing_fields` or `almanac_kinds` rows in
`internal/facts/*.yaml`, or when changing `services/almanac`.

## Running the install gate

1. Point `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and `PMT_TEST_INSTALL_EU5` at each game's
   install folder, then run `TestService_BuildInstalls`:

   ```powershell
   go test -v -run TestService_BuildInstalls ./services/almanac
   ```

   Inspect the logged subject, canvas node, wire, tree and detail counts for each game and verify
   that zero canvases or details fail.
