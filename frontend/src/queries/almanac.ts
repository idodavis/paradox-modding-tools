import { defineQueryOptions } from "@pinia/colada";

import type { BrowserSection, Canvas, Filter } from "@services/almanac/models";
import * as almanac from "@services/almanac/service";

/** What the browser lists: a tab's kinds, the search, the subject, and the open groups. */
interface BrowserRequest {
  kinds: string[];
  search: string;
  subject: string;
  open: string[];
}

export const ALMANAC_QUERY_KEYS = {
  root: ["almanac"] as const,
  defaults: () => [...ALMANAC_QUERY_KEYS.root, "defaults"] as const,
  canvas: (subject: string, filter: Filter) =>
    [...ALMANAC_QUERY_KEYS.root, "canvas", subject, filter] as const,
  detail: (id: string) => [...ALMANAC_QUERY_KEYS.root, "detail", id] as const,
  browserTabs: () => [...ALMANAC_QUERY_KEYS.root, "browser-tabs"] as const,
  browser: ({ kinds, search, subject, open }: BrowserRequest) =>
    [...ALMANAC_QUERY_KEYS.root, "browser", kinds, search, subject, open] as const,
  ownSubjects: () => [...ALMANAC_QUERY_KEYS.root, "own-subjects"] as const,
};

export const defaultsQuery = defineQueryOptions({
  key: ALMANAC_QUERY_KEYS.defaults(),
  query: () => almanac.Defaults(),
});

export const canvasQuery = defineQueryOptions(
  ({ subject, filter }: { subject: string; filter: Filter }) => ({
    key: ALMANAC_QUERY_KEYS.canvas(subject, filter),
    query: () => almanac.BuildCanvas(subject, filter),
    // The last canvas shows until the new one arrives, so the view never blanks.
    placeholderData: (previous: Canvas | undefined) => previous,
  }),
);

export const detailQuery = defineQueryOptions((id: string) => ({
  key: ALMANAC_QUERY_KEYS.detail(id),
  query: () => almanac.BuildDetail(id),
}));

export const browserTabsQuery = defineQueryOptions({
  key: ALMANAC_QUERY_KEYS.browserTabs(),
  query: async () => (await almanac.ListBrowserTabs()) ?? [],
});

/** Lists a tab's groups, with the subjects of the open ones. */
export const browserQuery = defineQueryOptions((request: BrowserRequest) => ({
  key: ALMANAC_QUERY_KEYS.browser(request),
  query: async () =>
    (await almanac.ListBrowser(request.kinds, request.search, request.subject, request.open)) ?? [],
  placeholderData: (previous: BrowserSection[] | undefined) => previous,
}));

export const ownSubjectsQuery = defineQueryOptions({
  key: ALMANAC_QUERY_KEYS.ownSubjects(),
  query: async () => (await almanac.ListOwnSubjects()) ?? [],
});
