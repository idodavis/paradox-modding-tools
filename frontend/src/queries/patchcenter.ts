import { defineQueryOptions } from "@pinia/colada";

import * as patchcenter from "@services/patchcenter/service";

export const PATCHCENTER_QUERY_KEYS = {
  root: ["patchcenter"] as const,
  patches: () => [...PATCHCENTER_QUERY_KEYS.root, "patches"] as const,
  ties: () => [...PATCHCENTER_QUERY_KEYS.root, "ties"] as const,
  patch: (version: string) => [...PATCHCENTER_QUERY_KEYS.root, "patch", version] as const,
};

export const patchesQuery = defineQueryOptions({
  key: PATCHCENTER_QUERY_KEYS.patches(),
  query: async () => (await patchcenter.ListPatches()) ?? [],
});

export const tiesQuery = defineQueryOptions({
  key: PATCHCENTER_QUERY_KEYS.ties(),
  query: async () => (await patchcenter.ListTies()) ?? [],
});

export const patchQuery = defineQueryOptions((version: string) => ({
  key: PATCHCENTER_QUERY_KEYS.patch(version),
  query: () => patchcenter.FindPatch(version),
}));
