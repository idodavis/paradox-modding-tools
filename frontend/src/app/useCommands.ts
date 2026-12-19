import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { COMMANDS, findFailure, keepRecentId, listShortcuts } from "@/app/commands";
import type { CommandFacts, ListedCommand } from "@/app/commands";
import { useFrame } from "@/app/useFrame";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useToasts } from "@/lib/useToasts";
import { installsQuery } from "@/queries/workspace";

/** Returns what the commands' tests ask about, every command as it is now, and what runs one. */
export function useCommands() {
  const frame = useFrame();
  const { openWorkspace, readSetting } = useSettings();
  const { data: installs } = useQuery(installsQuery);
  const { showError } = useToasts();

  const facts = computed<CommandFacts>(() => ({
    openWorkspace: openWorkspace.value ?? null,
    install: installs.value?.find((install) => install.id === openWorkspace.value?.installId),
  }));
  const changedShortcuts = computed(() =>
    readSetting<Record<string, string[]>>(FRAME_SETTINGS.shortcuts, {}),
  );
  const commands = computed<ListedCommand[]>(() =>
    COMMANDS.map((command) => ({
      command,
      shortcuts: listShortcuts(command, changedShortcuts.value),
      failure: findFailure(command, facts.value),
    })),
  );

  /** Runs a command that applies now, and says its failure once. One that does not is left. */
  async function runCommand(id: string) {
    const listed = commands.value.find((other) => other.command.id === id);
    if (listed === undefined || listed.failure !== "") {
      return;
    }

    keepRecentId(id);
    try {
      await listed.command.run(frame, facts.value);
    } catch (error) {
      showError(listed.command.label, error);
    }
  }

  return { facts, commands, runCommand };
}
