import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";

import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { readQuery } from "@/lib/query";
import {
  deletedPathsQuery,
  installsQuery,
  useDeleteInstall,
  useSaveInstall,
} from "@/queries/workspace";
import type { ID } from "@internal/install";
import type { Install } from "@services/app";

/** Returns every install, and what adds, changes and deletes one. */
export function useInstalls() {
  const { state: installsState } = useQuery(installsQuery);
  const { mutateAsync: save } = useSaveInstall();
  const { mutate: deleteInstall } = useDeleteInstall();
  const confirmDialog = useOverlay().create(ConfirmDialog);

  /**
   * Adds an install, where it has no id, or changes the one that has it. Returns its id, and ""
   * where Go refused it, which the mutation says.
   */
  function saveInstall(saved: Omit<Install, "scannedAt">) {
    return save(saved).catch(() => "");
  }

  /** Deletes an install once the user has read what goes with it and said so. */
  async function removeInstall(install: Omit<Install, "scannedAt">) {
    const paths = (await readQuery(deletedPathsQuery(install.id))) ?? [];
    const isConfirmed = await confirmDialog.open({
      title: `Delete ${install.name} ${install.version} from PMT?`,
      description: `PMT forgets this install and deletes what it read of it: ${paths.join(", ")}. The game and its files stay as they are.`,
      confirmLabel: "Delete",
      isDestructive: true,
    });

    if (isConfirmed) {
      deleteInstall(install.id);
    }
  }

  /** Returns the installs of one game that PMT has and that Steam knows. */
  function listGameInstalls(game: ID) {
    return (installsState.value.data ?? []).filter((install) => install.game === game);
  }

  return { installsState, listGameInstalls, saveInstall, removeInstall };
}
