import { useQuery } from "@pinia/colada";
import { computed } from "vue";
import { useRoute } from "vue-router";

import { COMMANDS, describeShortcut, findFailure } from "@/app/commands";
import type { CommandContext, ListedCommand } from "@/app/commands";
import { useFrame } from "@/app/useFrame";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { APP_WINDOW_NAME } from "@/app/windows";
import { findActiveTab } from "@/lib/tabs";
import { useToasts } from "@/lib/useToasts";
import { layoutQuery } from "@/queries/app";
import { installsQuery } from "@/queries/workspace";
import { SettingKey } from "@services/app";

/** Returns what the commands' tests ask about, every command as it is now, and what runs one. */
export function useCommands() {
  const frame = useFrame();
  const { readSetting } = useSettings();
  const { openWorkspace } = useOpenedWorkspace();
  const { data: installs } = useQuery(installsQuery);
  const { data: appWindow } = useQuery(layoutQuery(APP_WINDOW_NAME));
  const route = useRoute();
  const { showError } = useToasts();

  const context = computed<CommandContext>(() => {
    const install = installs.value?.find((other) => other.id === openWorkspace.value?.installId);

    return {
      openWorkspace: openWorkspace.value ?? null,
      install,
      isInstallFound: install?.isMissing === false,
      page: typeof route.name === "string" ? route.name : "",
      activeTab: findActiveTab(appWindow.value).tab,
    };
  });
  const changedShortcuts = computed(() =>
    readSetting<Record<string, string[]>>(SettingKey.ShortcutsSetting),
  );
  const commands = computed<ListedCommand[]>(() =>
    COMMANDS.map((command) => {
      const shortcuts = changedShortcuts.value[command.id] ?? command.shortcuts;

      return {
        command,
        shortcuts,
        kbds: shortcuts.length > 0 ? [describeShortcut(shortcuts[0])] : [],
        failure: findFailure(command, context.value),
      };
    }),
  );

  function findCommand(id: string) {
    return commands.value.find((listed) => listed.command.id === id);
  }

  /** Runs a command that applies now, and says its failure once. One that does not is left. */
  async function runCommand(id: string) {
    const listed = findCommand(id);
    if (listed === undefined || listed.failure !== "") {
      return;
    }

    try {
      await listed.command.run(frame, context.value);
    } catch (error) {
      showError(listed.command.label, error);
    }
  }

  /** Returns commands by their ids as the items of a menu, one that does not apply now off. */
  function listMenuItems(ids: string[]) {
    return ids
      .map(findCommand)
      .filter((listed) => listed !== undefined)
      .map((listed) => ({
        label: listed.command.label,
        icon: listed.command.icon,
        kbds: listed.kbds,
        disabled: listed.failure !== "",
        onSelect: () => void runCommand(listed.command.id),
      }));
  }

  return { context, commands, findCommand, listMenuItems, runCommand };
}
