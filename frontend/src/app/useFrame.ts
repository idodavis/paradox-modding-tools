import { useOverlay } from "@nuxt/ui/composables";
import { createSharedComposable } from "@vueuse/core";
import { Browser } from "@wailsio/runtime";
import { defineAsyncComponent } from "vue";

import type { Frame, PickedList } from "@/app/commands";
import { FILES_GROUP, WORKSPACES_GROUP } from "@/app/palette";
import { invertMode } from "@/app/themes";
import { useSettings } from "@/app/useSettings";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import { useToasts } from "@/lib/useToasts";
import { Service, SettingKey } from "@services/app";

/**
 * Returns the acts of the frame, the same ones to every caller: its dialogs open once each,
 * whoever asks.
 */
export const useFrame = createSharedComposable((): Frame => {
  const overlay = useOverlay();
  const { readSetting, writeSetting } = useSettings();
  const { copyBugReport } = useToasts();
  const { leaveUnsavedTexts } = useUnsavedTexts();

  const palette = overlay.create(defineAsyncComponent(() => import("./PaletteDialog.vue")));
  const settings = overlay.create(
    defineAsyncComponent(() => import("./settings/SettingsDialog.vue")),
  );
  const help = overlay.create(defineAsyncComponent(() => import("./HelpDialog.vue")));
  const modWorks = overlay.create(defineAsyncComponent(() => import("./HowModWorksDialog.vue")));
  const dumpsGuide = overlay.create(defineAsyncComponent(() => import("./DumpsGuideDialog.vue")));
  const releases = overlay.create(defineAsyncComponent(() => import("./ReleasesDialog.vue")));
  const licenses = overlay.create(defineAsyncComponent(() => import("./LicensesDialog.vue")));

  const dialogs = [palette, settings, help, modWorks, dumpsGuide, releases, licenses];

  /** Opens one of the frame's dialogs, and closes any other of them first. */
  function openAlone<Props>(
    dialog: { id: symbol; open: (props?: Props) => unknown },
    props?: NoInfer<Props>,
  ) {
    dialogs.filter((other) => other.id !== dialog.id).forEach((other) => other.close());
    dialog.open(props);
  }

  // What is typed and the group handed over are the palette's props, which it changes through
  // here, so that each call opens it anew whatever it showed. Settings is told what it shows the
  // same way.
  function openPalette(typed: string, groupId: string, asked?: PickedList) {
    openAlone(palette, {
      typed,
      groupId,
      asked,
      "onUpdate:typed": (newTyped: string) => palette.patch({ typed: newTyped }),
      "onUpdate:groupId": (newGroupId: string) =>
        palette.patch({ groupId: newGroupId, asked: undefined }),
    });
  }

  return {
    openPalette: (typed) => openPalette(typed, ""),
    pickWorkspace: () => openPalette("", WORKSPACES_GROUP),
    pickFile: () => openPalette("", FILES_GROUP),
    pickFrom: (asked) => openPalette("", asked.id, asked),
    openSettings: (key) =>
      openAlone(settings, {
        shown: key,
        "onUpdate:shown": (newShown: string) => settings.patch({ shown: newShown }),
      }),
    openHelp: (shown) => openAlone(help, { shown }),
    openModWorks: (game, modName) => openAlone(modWorks, { game, modName }),
    openDumpsGuide: () => openAlone(dumpsGuide),
    openReleases: () => openAlone(releases),
    openLicenses: () => openAlone(licenses),
    switchMode: () =>
      writeSetting(SettingKey.ModeSetting, invertMode(readSetting(SettingKey.ModeSetting))),
    switchTips: () => writeSetting(SettingKey.TipsSetting, !readSetting(SettingKey.TipsSetting)),
    copyBugReport,
    reportBug: async () => Browser.OpenURL((await Service.DescribeBugReport()).address),
    leaveUnsavedTexts,
  };
});
