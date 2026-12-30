# Checking coats of arms on real installs

Run the real-install coat sweep over Crusader Kings III, Victoria 3 and Europa Universalis V when
changing `coats` rows in `internal/facts/*.yaml`, `internal/coat`, or `services/visual`.

## Running the install gate

1. Point `PMT_TEST_INSTALL_CK3`, `PMT_TEST_INSTALL_VIC3` and `PMT_TEST_INSTALL_EU5` at each game's
   install folder, then run `TestResolveCoatsOnInstalls`:

   ```powershell
   go test -v -run TestResolveCoatsOnInstalls ./services/visual
   ```

   Inspect the logged counts of resolved coats, layers, textures and colors, and verify that zero
   coats fail to resolve.
