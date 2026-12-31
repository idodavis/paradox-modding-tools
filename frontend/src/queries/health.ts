import { defineQueryOptions } from "@pinia/colada";

import * as health from "@services/health/service";
import type { Site } from "@services/workspace/models";

export const HEALTH_QUERY_KEYS = {
  root: ["health"] as const,
  /** Covers what never changes and is read with no workspace open, so no event names it. */
  tables: ["health-tables"] as const,
  checks: () => [...HEALTH_QUERY_KEYS.tables, "checks"] as const,
  severities: () => [...HEALTH_QUERY_KEYS.tables, "severities"] as const,
  topics: () => [...HEALTH_QUERY_KEYS.tables, "topics"] as const,
  report: (order: string[]) => [...HEALTH_QUERY_KEYS.root, "report", order] as const,
  overview: () => [...HEALTH_QUERY_KEYS.root, "overview"] as const,
  errorLog: () => [...HEALTH_QUERY_KEYS.root, "error-log"] as const,
  compared: (left: Site, right: Site) =>
    [...HEALTH_QUERY_KEYS.root, "compared", left, right] as const,
  snippets: (sites: Site[]) => [...HEALTH_QUERY_KEYS.root, "snippets", sites] as const,
  readers: (key: string) => [...HEALTH_QUERY_KEYS.root, "readers", key] as const,
};

export const reportQuery = defineQueryOptions((order: string[]) => ({
  key: HEALTH_QUERY_KEYS.report(order),
  query: () => health.BuildReport(order),
}));

export const checksQuery = defineQueryOptions({
  key: HEALTH_QUERY_KEYS.checks(),
  query: async () => (await health.ListChecks()) ?? [],
});

export const severitiesQuery = defineQueryOptions({
  key: HEALTH_QUERY_KEYS.severities(),
  query: async () => (await health.ListSeverities()) ?? [],
});

export const topicsQuery = defineQueryOptions({
  key: HEALTH_QUERY_KEYS.topics(),
  query: async () => (await health.ListTopics()) ?? [],
});

export const overviewQuery = defineQueryOptions({
  key: HEALTH_QUERY_KEYS.overview(),
  query: async () => (await health.ListOverview()) ?? [],
});

export const errorLogQuery = defineQueryOptions({
  key: HEALTH_QUERY_KEYS.errorLog(),
  query: () => health.ListErrorLog(),
});

export const comparedQuery = defineQueryOptions(({ left, right }: { left: Site; right: Site }) => ({
  key: HEALTH_QUERY_KEYS.compared(left, right),
  query: () => health.CompareStatements(left, right),
}));

export const snippetsQuery = defineQueryOptions((sites: Site[]) => ({
  key: HEALTH_QUERY_KEYS.snippets(sites),
  query: async () => (await health.ListSnippets(sites)) ?? [],
}));

export const readersQuery = defineQueryOptions((key: string) => ({
  key: HEALTH_QUERY_KEYS.readers(key),
  query: async () => (await health.ListReaders(key)) ?? [],
}));
