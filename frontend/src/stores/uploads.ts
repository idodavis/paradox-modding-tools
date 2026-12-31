import { defineStore } from "pinia";
import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { pickBy } from "es-toolkit";
import { computed, ref } from "vue";

import { confirm, toast } from "@/lib/feedback";
import { saveUnsaved } from "@/pages/code/editor/models";
import { jobsQuery } from "@/queries/app";
import { listingQuery, writeListing } from "@/queries/publish";
import { JobKind } from "@services/app/models";
import type { Listing } from "@services/publish/models";
import * as publish from "@services/publish/service";

import { useWorkspaceStore } from "./workspace";

/** What is uploaded: a listing of the open workspace as the page has it, its key "" for a mod's own. */
interface Upload {
  modId: string;
  key: string;
  listing: Listing;
  visibility: string;
}

/** The uploads to Steam. One runs at a time, as a job of Go's that every app window sees. */
export const useUploadStore = defineStore("uploads", () => {
  const workspace = useWorkspaceStore();
  const cache = useQueryCache();
  const { data } = useQuery(jobsQuery);
  /** The jobs of the upload that runs and of those that failed. */
  const jobs = computed(() => (data.value ?? []).filter(({ kind }) => kind === JobKind.JobUpload));
  const running = computed(() => jobs.value.find((job) => !job.error));
  /** The versions that this app window sent, by the job's id. */
  const sentVersions = ref<Record<string, string>>({});

  const { mutate: start, isLoading: isStarting } = useMutation({
    mutation: async ({ modId, key, listing, visibility }: Upload) => {
      const id = toJobId(modId, key);
      clear(id);
      const saved = cache.getQueryData(listingQuery({ modId, key }).key);
      const typed = pickBy(listing, (value, field) => value !== saved?.[field]);
      await writeListing({ modId, key }, typed);
      // An older listing sends a zip, so nothing typed is left behind.
      const unsent = "Without saving, the upload sends the text on the disk. What you typed stays.";
      if (!key && !(await saveUnsaved("Uploading", modId, unsent))) return;
      const { version } = await publish.ReadListing(modId, key);
      if (await publish.Publish(modId, key, visibility)) sentVersions.value[id] = version;
    },
  });
  const { mutate: stop, isLoading: isStopping } = useMutation({
    mutation: () => publish.StopUpload(),
    onSuccess: (description) => {
      if (description) toast?.add({ title: "Upload stopped", description });
    },
  });

  /** Returns the id that Go gives the job of a listing in the active workspace. */
  function toJobId(modId: string, key: string): string {
    return [workspace.activeId(), modId, key].join(":");
  }

  function clear(id: string): void {
    delete sentVersions.value[id];
  }

  /**
   * Asks before an act that ends the running upload, such as "Closing PMT", and stops it. Returns
   * false if the user cancels.
   */
  async function confirmStop(action: string, button: string): Promise<boolean> {
    if (!running.value) return true;
    const choice = await confirm.open({
      title: "Stop the upload?",
      body: `An upload to Steam is running. ${action} stops it, and Steam may already have applied part of it.`,
      confirm: button,
      destructive: true,
    });

    if (choice === true) await publish.StopUpload();

    return choice === true;
  }

  return {
    sentVersions,
    jobs,
    running,
    isStarting,
    isStopping,
    start,
    stop,
    toJobId,
    clear,
    confirmStop,
  };
});
