import { omit } from "es-toolkit";
import { defineStore } from "pinia";
import { computed, shallowRef } from "vue";

import type { ModRow } from "@/lib/modFields";
import type { Mod } from "@services/workspace/models";

/** Holds what the user filled in of the workspace to make for one game. */
interface WorkspaceForm {
  /** "" stands for the first of the game's installs. */
  installId: string;
  /** Unset until the user types one. */
  name?: string;
  /** "" stands for the game's base language. */
  language: string;
  /** The name of the playset the mods came from, or "". */
  playset: string;
  /** In load order. */
  rows: ModRow[];
  /** The mods of a playset or a copied workspace that are off or missing, so are not in the rows. */
  skipped: Mod[];
}

const EMPTY_FORM: WorkspaceForm = {
  installId: "",
  language: "",
  playset: "",
  rows: [],
  skipped: [],
};

export const useNewWorkspaceStore = defineStore("newWorkspace", () => {
  /** The picked game, or "". */
  const gameId = shallowRef("");
  /** The form of each game, kept until its workspace is made. */
  const forms = shallowRef<Record<string, WorkspaceForm>>({});
  const form = computed(() => forms.value[gameId.value] ?? EMPTY_FORM);

  function change(changes: Partial<WorkspaceForm>): void {
    forms.value = { ...forms.value, [gameId.value]: { ...form.value, ...changes } };
  }

  /** Empties the picked game's form. */
  function clear(): void {
    forms.value = omit(forms.value, [gameId.value]);
  }

  return { gameId, forms, form, change, clear };
});
