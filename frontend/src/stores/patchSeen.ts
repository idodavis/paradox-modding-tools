/**
 * The newest game version whose patches name the workspace's mods, and the
 * newest one the Patch Center has shown, kept for each workspace.
 */
import { useQuery } from "@pinia/colada";
import { useLocalStorage } from "@vueuse/core";
import { computed } from "vue";

import { workspaceKey } from "@/lib/storage";
import { reportQuery } from "@/queries/health";
import { patchesQuery, tiesQuery } from "@/queries/patchcenter";

import { useWorkspaceStore } from "./workspace";

/**
 * useSeenPatch returns the newest version that touches the workspace's mods,
 * the version the Patch Center last showed, and whether the first is newer.
 */
export function useSeenPatch() {
  const workspace = useWorkspaceStore();
  const { data: patches } = useQuery(() => ({ ...patchesQuery, enabled: workspace.isOpen() }));
  const { data: ties } = useQuery(() => ({ ...tiesQuery, enabled: workspace.isOpen() }));
  const { data: report } = useQuery(() => ({
    ...reportQuery(workspace.listModIds()),
    enabled: workspace.isOpen(),
  }));
  const shown = useLocalStorage(() => workspaceKey(workspace.activeId(), "patchCenter.shown"), "", {
    writeDefaults: false,
  });

  // An external mod is not the user's to patch, so what touches it is not new.
  const newest = computed(() => {
    const own = new Set(workspace.listOwnMods().map((mod) => mod.id));
    const touching = new Set([
      ...(ties.value ?? []).filter((tie) => own.has(tie.modId)).map((tie) => tie.version),
      ...(report.value?.patch.diagnostics ?? [])
        .filter((diagnostic) => own.has(diagnostic.origin))
        .map((diagnostic) => diagnostic.facts?.version ?? ""),
    ]);

    return patches.value?.find((patch) => touching.has(patch.version))?.version ?? "";
  });
  const isNew = computed(() => {
    const position = (version: string) =>
      patches.value?.findIndex((patch) => patch.version === version) ?? -1;

    return !!newest.value && (!shown.value || position(newest.value) < position(shown.value));
  });

  return { newest, shown, isNew };
}
