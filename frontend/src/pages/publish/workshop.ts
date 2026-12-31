import { useMutation } from "@pinia/colada";
import { Dialogs } from "@wailsio/runtime";
import { intersection, partition } from "es-toolkit";
import { toValue, type MaybeRefOrGetter } from "vue";

import { ordinal } from "@/lib/format";
import { listMoved } from "@/lib/order";
import * as app from "@services/app/service";
import type { Difference } from "@services/publish/models";
import * as publish from "@services/publish/service";

/** AGREEMENT_URL is the address of the Steam Workshop agreement. */
export const AGREEMENT_URL = "https://steamcommunity.com/sharedfiles/workshoplegalagreement";

/** ZIP is the file dialog's filter for zip files. */
export const ZIP = [{ DisplayName: "Zip", Pattern: "*.zip" }];

/**
 * Groups what differs of a listing. The one difference of a collection's mods becomes a row for each
 * mod taken out, put in or moved, with its name as the path.
 */
export function groupListing(
  listing: Difference[] | null,
): { label: string; differences: Difference[] }[] {
  const [[mods], page] = partition(listing ?? [], ({ field }) => field === "mods");
  const before = mods?.before?.split("\n").filter(Boolean) ?? [];
  const after = mods?.after?.split("\n").filter(Boolean) ?? [];
  const placeOf = (names: string[], name: string) => ordinal(names.indexOf(name) + 1);
  const toRow = (status: string, name: string): Difference => ({
    field: "mods",
    relativePath: name,
    status,
    gained: 0,
    lost: 0,
  });

  // Among those on both sides, so that a mod put in or taken out moves no other.
  const moved = listMoved(intersection(before, after), intersection(after, before));

  return [
    { label: "Page", differences: page },
    {
      label: "Mods",
      differences: [
        ...(mods?.removed ?? []).map((name) => toRow("removed", name)),
        ...(mods?.added ?? []).map((name) => ({
          ...toRow("added", name),
          after: placeOf(after, name),
        })),
      ],
    },
    {
      label: "Load Order",
      differences: moved.map(({ id }) => {
        const [from, to] = [placeOf(before, id), placeOf(after, id)];

        return { ...toRow("changed", id), before: from === to ? "" : from, after: to };
      }),
    },
  ].filter(({ differences }) => differences.length);
}

/** useZip returns a mutation that saves a mod's upload as a zip. A cancelled dialog saves nothing. */
export function useZip(modId: MaybeRefOrGetter<string>, saved?: (path: string) => void) {
  const toast = useToast();

  return useMutation({
    mutation: async (filename: string) => {
      const path = await Dialogs.SaveFile({
        Filename: `${filename || "mod"}.zip`,
        Filters: ZIP,
      });
      if (path) await publish.WriteZip(toValue(modId), path);

      return path;
    },
    onSuccess: (path) => {
      if (!path) return;
      saved?.(path);
      toast.add({
        title: "Zip saved",
        description: path,
        color: "success",
        actions: [{ label: "Show in the file manager", onClick: () => void app.ShowFolder(path) }],
      });
    },
  });
}
