import { useQuery } from "@pinia/colada";
import { useRouter } from "vue-router";

import { findOpeningPage } from "@/app/pages";
import { NO_PAGE } from "@/app/router";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import { askConfirm } from "@/lib/dialog";
import { removeKept } from "@/lib/kept";
import { didSettle, readQuery } from "@/lib/query";
import { useToasts } from "@/lib/useToasts";
import { settingsQuery } from "@/queries/app";
import { useDeleteWorkspace, useOpenWorkspace, workspacesQuery } from "@/queries/workspace";
import type { Workspace } from "@services/workspace";

/** Returns every workspace, and what enters and removes one. */
export function useWorkspaces() {
  const router = useRouter();
  const { state: workspacesState } = useQuery(workspacesQuery);
  const { mutateAsync: openWorkspace } = useOpenWorkspace();
  const { mutateAsync: deleteWorkspace } = useDeleteWorkspace();
  const { showToast } = useToasts();
  const { leaveUnsavedTexts } = useUnsavedTexts();

  /**
   * Opens a workspace with the app windows it had, on the page its setting names, else on the
   * first page it shows, once the user said what becomes of the open one's unsaved text. Returns
   * whether it opened: a failure is said by the mutation, and leaves the page as it is.
   */
  async function enterWorkspace(id: string) {
    if (!(await leaveUnsavedTexts()) || !(await didSettle(openWorkspace(id)))) {
      return false;
    }

    const page = findOpeningPage((await readQuery(settingsQuery(id))) ?? []);

    await router.push({ name: page?.name ?? NO_PAGE });

    return true;
  }

  /**
   * Removes a workspace from PMT once the user said so, and its agent folder with it where they
   * said that too. A question closed with no answer removes nothing. Returns whether it was
   * removed: a refusal is said by the mutation.
   */
  async function removeWorkspace(workspace: Workspace) {
    const isConfirmed = await askConfirm({
      title: `Remove ${workspace.name} from PMT?`,
      description:
        "The workspace leaves PMT. Its mod folders stay on disk, and you can add them to another workspace.",
      confirmLabel: "Remove workspace",
      isDestructive: true,
    });
    if (!isConfirmed) {
      return false;
    }

    const withAgentFolder = workspace.hasAgentFolder
      ? await askConfirm({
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
    if (!(await didSettle(deleteWorkspace({ id: workspace.id, options: { withAgentFolder } })))) {
      return false;
    }

    removeKept({ workspace: workspace.id });
    showToast({
      title: `${workspace.name} is removed from PMT`,
      description: withAgentFolder
        ? "Its agent folder went to PMT's trash."
        : workspace.hasAgentFolder
          ? `Its agent folder stays at ${workspace.agentFolder}.`
          : "The folders of its mods stay on disk.",
    });

    return true;
  }

  return { workspacesState, enterWorkspace, removeWorkspace };
}
