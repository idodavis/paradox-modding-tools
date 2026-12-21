import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { useRouter } from "vue-router";

import { findOpeningPage } from "@/app/pages";
import { NO_PAGE } from "@/app/router";
import { findSettingValue } from "@/app/useSettings";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { removeKept } from "@/lib/kept";
import { readQuery } from "@/lib/query";
import { useToasts } from "@/lib/useToasts";
import { settingsQuery } from "@/queries/app";
import { useDeleteWorkspace, useOpenWorkspace, workspacesQuery } from "@/queries/workspace";
import { SettingKey } from "@services/app";
import type { Workspace } from "@services/workspace";

/** Returns every workspace, and what enters and removes one. */
export function useWorkspaces() {
  const router = useRouter();
  const { state: workspacesState } = useQuery(workspacesQuery);
  const { mutateAsync: openWorkspace } = useOpenWorkspace();
  const { mutateAsync: deleteWorkspace } = useDeleteWorkspace();
  const confirmDialog = useOverlay().create(ConfirmDialog);
  const { showToast } = useToasts();
  const { leaveUnsavedTexts } = useUnsavedTexts();

  /**
   * Opens a workspace with the app windows it had, on the page its setting names, else on the
   * first page it shows, once the user said what becomes of the open one's unsaved text. Returns
   * whether it opened: a failure is said by the mutation, and leaves the page as it is.
   */
  async function enterWorkspace(id: string) {
    const isOpen =
      (await leaveUnsavedTexts()) &&
      (await openWorkspace(id).then(
        () => true,
        () => false,
      ));
    if (!isOpen) {
      return false;
    }

    const settings = (await readQuery(settingsQuery(id))) ?? [];
    const page = findOpeningPage(
      findSettingValue(settings, SettingKey.OpensOnSetting, ""),
      findSettingValue<string[]>(settings, SettingKey.PagesSetting, []),
    );

    await router.push({ name: page?.name ?? NO_PAGE });

    return true;
  }

  /**
   * Removes a workspace from PMT once the user said so, and its agent folder with it where they
   * said that too. A question closed with no answer removes nothing. Returns whether it was
   * removed: a refusal is said by the mutation.
   */
  async function removeWorkspace(workspace: Workspace) {
    const isConfirmed = await confirmDialog.open({
      title: `Remove ${workspace.name} from PMT?`,
      description:
        "PMT forgets the workspace and what it kept for it. The folders of its mods stay on disk.",
      confirmLabel: "Remove",
      isDestructive: true,
    });
    if (!isConfirmed) {
      return false;
    }

    const withAgentFolder: boolean | undefined = workspace.hasAgentFolder
      ? await confirmDialog.open({
          title: "Delete its agent folder too?",
          description: `${workspace.agentFolder} holds what agents kept for this workspace. Deleted, it goes to PMT's trash.`,
          confirmLabel: "Remove and delete the folder",
          cancelLabel: "Remove, keep the folder",
          isDestructive: true,
        })
      : false;
    if (withAgentFolder === undefined) {
      return false;
    }

    const kept = workspace.hasAgentFolder
      ? `Its agent folder stays at ${workspace.agentFolder}.`
      : "The folders of its mods stay on disk.";

    return deleteWorkspace({ id: workspace.id, withAgentFolder }).then(
      () => {
        removeKept({ workspace: workspace.id });
        showToast({
          title: `${workspace.name} is removed from PMT`,
          description: withAgentFolder ? "Its agent folder went to PMT's trash." : kept,
        });

        return true;
      },
      () => false,
    );
  }

  return { workspacesState, enterWorkspace, removeWorkspace };
}
