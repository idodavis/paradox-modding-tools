import { defineQueryOptions, useMutation, useQueryCache } from "@pinia/colada";
import { Browser } from "@wailsio/runtime";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import type { Listing } from "@services/publish/models";
import * as publish from "@services/publish/service";

/** Names one listing of a mod. The key is "" for the mod's own listing. */
interface ListingId {
  modId: string;
  key: string;
}

export const PUBLISH_QUERY_KEYS = {
  root: ["publish"] as const,
  mods: () => [...PUBLISH_QUERY_KEYS.root, "mod"] as const,
  /** Covers what is read of a mod's listings, but for their uploads. */
  mod: (modId: string) => [...PUBLISH_QUERY_KEYS.mods(), modId] as const,
  listings: (modId: string) => [...PUBLISH_QUERY_KEYS.mod(modId), "listings"] as const,
  listing: ({ modId, key }: ListingId) =>
    [...PUBLISH_QUERY_KEYS.mod(modId), "listing", key] as const,
  ignore: (modId: string) => [...PUBLISH_QUERY_KEYS.mod(modId), "ignore"] as const,
  changeNotes: ({ modId, key }: ListingId) =>
    [...PUBLISH_QUERY_KEYS.mod(modId), "change-notes", key] as const,
  /** Covers what hangs on the files of the mods: each upload and its comparison with Steam. */
  uploads: () => [...PUBLISH_QUERY_KEYS.root, "uploads"] as const,
  modUploads: (modId: string) => [...PUBLISH_QUERY_KEYS.uploads(), modId] as const,
  upload: ({ modId, key }: ListingId) =>
    [...PUBLISH_QUERY_KEYS.modUploads(modId), "upload", key] as const,
  comparison: ({ modId, key }: ListingId) =>
    [...PUBLISH_QUERY_KEYS.modUploads(modId), "comparison", key] as const,
  comparedFile: ({ modId, key }: ListingId, relativePath: string) =>
    [...PUBLISH_QUERY_KEYS.modUploads(modId), "file", key, relativePath] as const,
  ownListings: () => [...PUBLISH_QUERY_KEYS.root, "own-listings"] as const,
  ownListingsOf: (modIds: string[]) => [...PUBLISH_QUERY_KEYS.ownListings(), modIds] as const,
  dlc: () => [...PUBLISH_QUERY_KEYS.root, "dlc"] as const,
  tags: () => [...PUBLISH_QUERY_KEYS.root, "tags"] as const,
  steamStatus: () => [...PUBLISH_QUERY_KEYS.root, "steam-status"] as const,
  hasSteam: () => [...PUBLISH_QUERY_KEYS.root, "has-steam"] as const,
  uploadSteps: () => [...PUBLISH_QUERY_KEYS.root, "upload-steps"] as const,
  html: (bbcode: string) => [...PUBLISH_QUERY_KEYS.root, "html", bbcode] as const,
  bbcode: (html: string) => [...PUBLISH_QUERY_KEYS.root, "bbcode", html] as const,
};

export const listingsQuery = defineQueryOptions((modId: string) => ({
  key: PUBLISH_QUERY_KEYS.listings(modId),
  query: async () => (await publish.ListListings(modId)) ?? [],
}));

export const listingQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.listing(listing),
  query: () => publish.ReadListing(listing.modId, listing.key),
}));

/** Writes some fields of a listing, and leaves the others as the mod's files have them by now. */
export async function writeListing(
  { modId, key }: ListingId,
  changes: Partial<Listing>,
): Promise<void> {
  const current = await publish.ReadListing(modId, key);
  await publish.WriteListing(modId, key, { ...current, ...changes });
}

export const ownListingsQuery = defineQueryOptions((modIds: string[]) => ({
  key: PUBLISH_QUERY_KEYS.ownListingsOf(modIds),
  query: () => Promise.all(modIds.map((modId) => publish.ReadListing(modId, ""))),
}));

/** Lists what an upload sends. An older listing's files are in a zip that may stand anywhere. */
export const uploadQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.upload(listing),
  query: () => publish.ListUpload(listing.modId, listing.key),
  staleTime: UNWATCHED_STALE_TIME,
}));

export const ignoreQuery = defineQueryOptions((modId: string) => ({
  key: PUBLISH_QUERY_KEYS.ignore(modId),
  query: () => publish.ReadIgnore(modId),
}));

export const comparisonQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.comparison(listing),
  query: () => publish.CompareUpload(listing.modId, listing.key),
  staleTime: UNWATCHED_STALE_TIME,
}));

/** Returns a mutation that asks Steam again whether it is ready and what it has of a listing. */
export function useComparison() {
  const cache = useQueryCache();

  return useMutation({
    mutation: (listing: ListingId) => publish.FetchItem(listing.modId, listing.key),
    onSuccess: (comparison, listing) =>
      cache.setQueryData(comparisonQuery(listing).key, comparison),
    onSettled: () => cache.invalidateQueries({ key: steamStatusQuery.key }),
  });
}

export const comparedFileQuery = defineQueryOptions(
  ({ relativePath, ...listing }: ListingId & { relativePath: string }) => ({
    key: PUBLISH_QUERY_KEYS.comparedFile(listing, relativePath),
    query: async () => (await publish.CompareFile(listing.modId, listing.key, relativePath)) ?? [],
    staleTime: UNWATCHED_STALE_TIME,
  }),
);

export const changeNotesQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.changeNotes(listing),
  query: async () => (await publish.ListChangeNotes(listing.modId, listing.key)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

export const dlcQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.dlc(),
  query: async () => (await publish.ListDLC()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

export const tagsQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.tags(),
  query: () => publish.ListTags(),
  staleTime: UNWATCHED_STALE_TIME,
});

export const steamStatusQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.steamStatus(),
  query: () => publish.DescribeSteam(),
  staleTime: UNWATCHED_STALE_TIME,
});

export const hasSteamQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.hasSteam(),
  query: () => publish.HasSteam(),
});

/**
 * Opens a Workshop item's page in the Steam app, where its owner is signed in, or in the browser
 * where Steam is not on the computer.
 */
export async function openItem(workshopId: string): Promise<void> {
  await Browser.OpenURL(
    (await publish.HasSteam())
      ? `steam://url/CommunityFilePage/${workshopId}`
      : `https://steamcommunity.com/sharedfiles/filedetails/?id=${workshopId}`,
  );
}

export const uploadStepsQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.uploadSteps(),
  query: async () => (await publish.ListUploadSteps()) ?? [],
});

export const htmlQuery = defineQueryOptions((bbcode: string) => ({
  key: PUBLISH_QUERY_KEYS.html(bbcode),
  query: () => publish.ToHTML(bbcode),
}));

export const bbcodeQuery = defineQueryOptions((html: string) => ({
  key: PUBLISH_QUERY_KEYS.bbcode(html),
  query: () => publish.ToBBCode(html),
}));
