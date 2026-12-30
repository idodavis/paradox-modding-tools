import { defineQueryOptions, useMutation, useQueryCache } from "@pinia/colada";

import * as publish from "@services/publish/service";

/** Names one listing of a mod. The key is "" for the mod's own listing. */
interface ListingId {
  modId: string;
  key: string;
}

export const PUBLISH_QUERY_KEYS = {
  root: ["publish"] as const,
  /** Covers what is read of a mod's listings, but for their uploads. */
  mod: (modId: string) => [...PUBLISH_QUERY_KEYS.root, "mod", modId] as const,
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
  ignoreRules: () => [...PUBLISH_QUERY_KEYS.root, "ignore-rules"] as const,
  steamStatus: () => [...PUBLISH_QUERY_KEYS.root, "steam-status"] as const,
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

export const ownListingsQuery = defineQueryOptions((modIds: string[]) => ({
  key: PUBLISH_QUERY_KEYS.ownListingsOf(modIds),
  query: () => Promise.all(modIds.map((modId) => publish.ReadListing(modId, ""))),
}));

export const uploadQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.upload(listing),
  query: () => publish.ListUpload(listing.modId, listing.key),
}));

export const ignoreQuery = defineQueryOptions((modId: string) => ({
  key: PUBLISH_QUERY_KEYS.ignore(modId),
  query: () => publish.ReadIgnore(modId),
}));

export const comparisonQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.comparison(listing),
  query: () => publish.CompareUpload(listing.modId, listing.key),
}));

/** Returns a mutation that asks Steam again about a listing's item. */
export function useComparison() {
  const cache = useQueryCache();

  return useMutation({
    mutation: (listing: ListingId) => publish.FetchItem(listing.modId, listing.key),
    onSuccess: (comparison, listing) =>
      cache.setQueryData(comparisonQuery(listing).key, comparison),
  });
}

export const comparedFileQuery = defineQueryOptions(
  ({ relativePath, ...listing }: ListingId & { relativePath: string }) => ({
    key: PUBLISH_QUERY_KEYS.comparedFile(listing, relativePath),
    query: async () => (await publish.CompareFile(listing.modId, listing.key, relativePath)) ?? [],
  }),
);

export const changeNotesQuery = defineQueryOptions((listing: ListingId) => ({
  key: PUBLISH_QUERY_KEYS.changeNotes(listing),
  query: async () => (await publish.ListChangeNotes(listing.modId, listing.key)) ?? [],
}));

export const dlcQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.dlc(),
  query: async () => (await publish.ListDLC()) ?? [],
});

export const tagsQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.tags(),
  query: () => publish.ListTags(),
});

export const ignoreRulesQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.ignoreRules(),
  query: async () => (await publish.ListIgnoreRules()) ?? [],
});

export const steamStatusQuery = defineQueryOptions({
  key: PUBLISH_QUERY_KEYS.steamStatus(),
  query: () => publish.DescribeSteam(),
});

export const htmlQuery = defineQueryOptions((bbcode: string) => ({
  key: PUBLISH_QUERY_KEYS.html(bbcode),
  query: () => publish.ToHTML(bbcode),
}));

export const bbcodeQuery = defineQueryOptions((html: string) => ({
  key: PUBLISH_QUERY_KEYS.bbcode(html),
  query: () => publish.ToBBCode(html),
}));
