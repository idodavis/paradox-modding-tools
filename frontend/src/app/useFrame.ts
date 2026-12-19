import { useOverlay } from "@nuxt/ui/composables";
import { createSharedComposable } from "@vueuse/core";
import { Browser } from "@wailsio/runtime";
import { defineAsyncComponent } from "vue";

import type { Frame } from "@/app/commands";
import { WORKSPACES_GROUP } from "@/app/palette";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useToasts } from "@/lib/useToasts";
import { Service } from "@services/app";

/**
 * Returns the acts of the frame, the same ones to every caller: its dialogs open once each,
 * whoever asks.
 */
export const useFrame = createSharedComposable((): Frame => {
  const overlay = useOverlay();
  const { readSetting, writeSetting } = useSettings();
  const { copyText } = useToasts();

  const palette = overlay.create(defineAsyncComponent(() => import("./PaletteDialog.vue")));
  const settings = overlay.create(
    defineAsyncComponent(() => import("./settings/SettingsDialog.vue")),
  );
  const help = overlay.create(defineAsyncComponent(() => import("./HelpDialog.vue")));
  const modWorks = overlay.create(defineAsyncComponent(() => import("./HowModWorksDialog.vue")));
  const dumpsGuide = overlay.create(defineAsyncComponent(() => import("./DumpsGuideDialog.vue")));
  const releases = overlay.create(defineAsyncComponent(() => import("./ReleasesDialog.vue")));
  const licenses = overlay.create(defineAsyncComponent(() => import("./LicensesDialog.vue")));

  function switchMode() {
    const mode = readSetting(FRAME_SETTINGS.mode, "dark");
    const [from, to] = mode.startsWith("dark") ? ["dark", "light"] : ["light", "dark"];

    writeSetting(FRAME_SETTINGS.mode, mode.replace(from, to));
  }

  // What is typed and the group handed over are the palette's props, which it changes through
  // here, so that each call opens it anew whatever it showed. Settings is told what it shows the
  // same way.
  function openPalette(typed: string, groupId: string) {
    void palette.open({
      typed,
      groupId,
      "onUpdate:typed": (newTyped: string) => palette.patch({ typed: newTyped }),
      "onUpdate:groupId": (newGroupId: string) => palette.patch({ groupId: newGroupId }),
    });
  }

  return {
    openPalette: (typed) => openPalette(typed, ""),
    pickWorkspace: () => openPalette("", WORKSPACES_GROUP),
    openSettings: (key) =>
      void settings.open({
        shown: key,
        "onUpdate:shown": (newShown: string) => settings.patch({ shown: newShown }),
      }),
    openHelp: () => void help.open(),
    openModWorks: (game, modName) => void modWorks.open({ game, modName }),
    openDumpsGuide: () => void dumpsGuide.open(),
    openReleases: () => void releases.open(),
    openLicenses: () => void licenses.open(),
    switchMode,
    switchTips: () => writeSetting(FRAME_SETTINGS.tips, !readSetting(FRAME_SETTINGS.tips, true)),
    copyBugReport: async () => copyText("Diagnostics", (await Service.DescribeBugReport()).text),
    reportBug: async () => Browser.OpenURL((await Service.DescribeBugReport()).address),
  };
});
