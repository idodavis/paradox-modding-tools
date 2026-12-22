import { useQuery } from "@pinia/colada";
import { Events } from "@wailsio/runtime";
import { onScopeDispose, watch } from "vue";

import { useFrame } from "@/app/useFrame";
import { formatError } from "@/lib/format";
import { useToasts } from "@/lib/useToasts";
import { configErrorQuery, crashQuery } from "@/queries/app";
import { openWorkspaceQuery } from "@/queries/workspace";
import { AppJobChanged, WorkspaceGameClosed } from "@events";
import { JobState } from "@services/app";
import { Service } from "@services/workspace";

/**
 * Says what PMT has to say when it starts, each once and staying until closed: that config.json
 * could not be read, that the last run never closed, and that the game was updated. From then on
 * it says each job that fails and each game that closed having written other dumps, since no page
 * may be waiting for either. The main window alone calls it, so that each is said in one place.
 */
export function useStartToasts() {
  const frame = useFrame();
  const { showToast, showError } = useToasts();
  const { error: configError } = useQuery(configErrorQuery);
  const { data: hasCrashed } = useQuery(crashQuery);
  const { data: openWorkspace } = useQuery(openWorkspaceQuery);

  watch(configError, (error) => {
    if (error) {
      showToast({
        title: "Your settings and workspaces could not be read",
        description: `PMT started empty and leaves config.json as it is, so nothing you change is saved. Mend or move the file, then start PMT again. ${formatError(error)}`,
        color: "error",
        duration: 0,
      });
    }
  });

  watch(hasCrashed, () => {
    if (hasCrashed.value) {
      showToast({
        title: "PMT closed unexpectedly",
        description:
          "The last run ended without closing. Copy the bug report and paste it into a new issue on GitHub.",
        color: "warning",
        duration: 0,
        actions: [
          { label: "Copy the bug report", onClick: () => void frame.copyBugReport() },
          { label: "Report a bug", onClick: () => void frame.reportBug() },
        ],
      });
    }
  });

  watch(
    () => openWorkspace.value?.updatedFrom,
    (updatedFrom) => {
      if (updatedFrom && openWorkspace.value) {
        const { install } = openWorkspace.value;

        showToast({
          title: "Game updated",
          description: `${install.name} was updated from ${updatedFrom} to ${install.version}, and PMT scanned it again.`,
          duration: 0,
        });
      }
    },
  );

  onScopeDispose(
    Events.On(AppJobChanged, (event) => {
      if (event.data.jobState === JobState.JobError) {
        showError(event.data.title, event.data.error);
      }
    }),
  );

  onScopeDispose(
    Events.On(WorkspaceGameClosed, (event) => {
      const { installId, hasNewDumps } = event.data;
      if (!hasNewDumps) {
        return;
      }

      showToast({
        title: "The game closed",
        description: "It wrote its documentation anew. Rescan the install for PMT to read it.",
        duration: 0,
        actions: [
          {
            label: "Rescan the install",
            onClick: () =>
              void Service.RescanInstall(installId).catch((error: unknown) =>
                showError("Rescan the install", error),
              ),
          },
        ],
      });
    }),
  );
}
