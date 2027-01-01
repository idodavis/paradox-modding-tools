import { defineQueryOptions, useMutation, useQueryCache } from "@pinia/colada";
import { Browser } from "@wailsio/runtime";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import type { Listing } from "@services/publish/models";
import * as publish from "@services/publish/service";

/** Go's CollectionID, which stands in place of a mod's id for the workspace's collection. */
export const COLLECTION = "collection";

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
  dlc: () => [...PUBLISH_QUERY_KEYS.root, "dlc"] as const,
  tags: () => [...PUBLISH_QUERY_KEYS.root, "tags"] as const,
  steamStatus: () => [...PUBLISH_QUERY_KEYS.root, "steam-status"] as const,
  hasSteam: () => [...PUBLISH_QUERY_KEYS.root, "has-steam"] as const,
  uploadSteps: (modId: string) => [...PUBLISH_QUERY_KEYS.root, "upload-steps", modId] as const,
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

/** Tells whether an id is a Workshop item's. What a mod's descriptor names may be anything. */
export function isItemId(id: string): boolean {
  return /^\d+$/.test(id);
}

/** Opens a Workshop item's page. An id that is none opens nothing. */
export async function openItem(id: string): Promise<void> {
  if (isItemId(id)) await openPage(`sharedfiles/filedetails/?id=${id}`);
}

/** Opens the change notes of a Workshop item. An id that is none opens nothing. */
export async function openChangeNotes(id: string): Promise<void> {
  if (isItemId(id)) await openPage(`sharedfiles/filedetails/changelog/${id}`);
}

/** Opens a search for a mod's name in the Workshop of the game with a Steam app id. */
export async function openSearch(steamAppId: number, name: string): Promise<void> {
  await openPage(`workshop/browse/?appid=${steamAppId}&searchtext=${encodeURIComponent(name)}`);
}

/**
 * Opens a page of Steam's in the Steam app, where the user is signed in, or in the browser where
 * Steam is not on the computer.
 */
async function openPage(path: string): Promise<void> {
  const page = `https://steamcommunity.com/${path}`;
  await Browser.OpenURL((await publish.HasSteam()) ? `steam://openurl/${page}` : page);
}

export const uploadStepsQuery = defineQueryOptions((modId: string) => ({
  key: PUBLISH_QUERY_KEYS.uploadSteps(modId),
  query: async () => (await publish.ListUploadSteps(modId)) ?? [],
}));

export const htmlQuery = defineQueryOptions((bbcode: string) => ({
  key: PUBLISH_QUERY_KEYS.html(bbcode),
  query: () => publish.ToHTML(bbcode),
}));

export const bbcodeQuery = defineQueryOptions((html: string) => ({
  key: PUBLISH_QUERY_KEYS.bbcode(html),
  query: () => publish.ToBBCode(html),
}));
