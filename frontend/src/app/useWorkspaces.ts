import { useQuery } from "@pinia/colada";
import { useRouter } from "vue-router";

import { findOpeningPage } from "@/app/pages";
import { NO_PAGE } from "@/app/router";
import { FRAME_SETTINGS } from "@/app/useSettings";
import { readQuery } from "@/lib/query";
import { settingsQuery } from "@/queries/app";
import { useOpenWorkspace, workspacesQuery } from "@/queries/workspace";
import { Service } from "@services/app";

/** Returns every workspace, and what enters one. */
export function useWorkspaces() {
  const router = useRouter();
  const { state: workspacesState } = useQuery(workspacesQuery);
  const { mutateAsync: openWorkspace } = useOpenWorkspace();

  /**
   * Opens a workspace with the app windows it had, on the page its setting names, else on the
   * first page it shows. A failure to open is said by the mutation, and leaves the page as it is.
   */
  async function enterWorkspace(id: string) {
    const isOpen = await openWorkspace(id).then(
      () => true,
      () => false,
    );
    if (!isOpen) {
      return;
    }

    await Service.OpenLayout(id);

    const settings = (await readQuery(settingsQuery(id))) ?? [];
    const values = new Map(settings.map((setting) => [setting.key, setting.value as unknown]));
    const page = findOpeningPage(
      values.get(FRAME_SETTINGS.opensOn) as string,
      (values.get(FRAME_SETTINGS.hiddenPages) ?? []) as string[],
    );

    await router.push({ name: page?.name ?? NO_PAGE });
  }

  return { workspacesState, enterWorkspace };
}
