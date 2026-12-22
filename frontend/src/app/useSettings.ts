import { useQuery, useQueryCache } from "@pinia/colada";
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

/** Returns the value in force of a setting among those listed: its own, else the catalog's default. */
export function findSettingValue<Value>(settings: Setting[], key: SettingKey) {
  return settings.find((setting) => setting.key === key)?.value as Value;
}

/** Returns the CSS font family of the code font a setting names, with the app's own after it. */
export function makeCodeFontFamily(name: string) {
  return `"${name.replaceAll('"', "")}", "Geist Mono", monospace`;
}

/**
 * Returns the catalog with the values in force for the open workspace, or for the app alone
 * where none is open. The app's are read before the frontend starts (main.ts), and stand while a
 * workspace's are read, so a setting always has its value.
 */
export function useSettings() {
  const queryCache = useQueryCache();
  const { data: openWorkspace } = useQuery(openWorkspaceQuery);
  const workspaceId = computed(() => openWorkspace.value?.id ?? "");
  const { data: allSettings } = useQuery(() => ({
    ...settingsQuery(workspaceId.value),
    placeholderData: (previous: Setting[] | undefined) =>
      previous ?? queryCache.getQueryData(settingsQuery("").key),
  }));
  // A setting that only a workspace sets is listed while one is open.
  const settings = computed(() =>
    (allSettings.value ?? []).filter(
      (setting) => workspaceId.value !== "" || setting.owner !== SettingOwner.OwnerWorkspace,
    ),
  );
  const { mutate: saveSetting } = useSaveSetting();

  function findSetting(key: SettingKey) {
    return allSettings.value?.find((setting) => setting.key === key);
  }

  function readSetting<Value>(key: SettingKey) {
    return findSettingValue<Value>(allSettings.value ?? [], key);
  }

  /**
   * Sets a setting by its key where its value in force is set: for the open workspace where that
   * has its own, else for the app.
   */
  function writeSetting(key: SettingKey, value: unknown) {
    saveSetting({ key, value, workspaceId: findSetting(key)?.workspaceId ?? "" });
  }

  return { settings, findSetting, readSetting, writeSetting };
}
