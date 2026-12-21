import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { settingsQuery, useSaveSetting } from "@/queries/app";
import { openWorkspaceQuery } from "@/queries/workspace";
import { SettingOwner } from "@services/app";
import type { Setting, SettingKey } from "@services/app";

/** How script is indented, as the setting with Go's ControlIndent keeps it. */
export interface Indent {
  with: "tabs" | "spaces";
  /** The spaces an indent takes, and the width of a tab. */
  size: number;
}

/** Returns the value in force of a setting among those listed, and the fallback for none. */
export function findSettingValue<Value>(settings: Setting[], key: SettingKey, fallback: Value) {
  const found = settings.find((setting) => setting.key === key);

  return found === undefined ? fallback : (found.value as Value);
}

/**
 * Returns the open workspace and the catalog with the values in force for it, or for the app
 * alone where no workspace is open.
 */
export function useSettings() {
  const { data: openWorkspace } = useQuery(openWorkspaceQuery);
  const workspaceId = computed(() => openWorkspace.value?.id ?? "");
  const { state: settingsState } = useQuery(() => settingsQuery(workspaceId.value));
  // A setting that only a workspace sets is listed while one is open.
  const settings = computed(() =>
    (settingsState.value.data ?? []).filter(
      (setting) => workspaceId.value !== "" || setting.owner !== SettingOwner.OwnerWorkspace,
    ),
  );
  const { mutate: saveSetting } = useSaveSetting();

  /** Returns the value in force of a setting by its key, and the fallback until it is read. */
  function readSetting<Value>(key: SettingKey, fallback: Value) {
    return findSettingValue(settings.value, key, fallback);
  }

  /**
   * Sets a setting by its key where its value in force is set: for the open workspace where that
   * has its own, else for the app.
   */
  function writeSetting(key: SettingKey, value: unknown) {
    const found = settings.value.find((setting) => setting.key === key);
    const isWorkspaces = found?.isOwn || found?.owner === SettingOwner.OwnerWorkspace;

    saveSetting({ key, value, workspaceId: isWorkspaces ? workspaceId.value : "" });
  }

  return { openWorkspace, workspaceId, settings, readSetting, writeSetting };
}
