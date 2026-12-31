import { useQueryCache, type UseQueryOptions } from "@pinia/colada";

/** How long an answer about what PMT does not watch stays fresh, in milliseconds. */
export const UNWATCHED_STALE_TIME = 30_000;

/**
 * Reads a query outside a component, from the cache if it is fresh. A query with no answer yet
 * always gets one from Go: one a closing workspace emptied, and one whose read was cancelled.
 * Throws if Go fails.
 */
export async function loadQuery<T>(options: UseQueryOptions<T>): Promise<T | undefined> {
  const cache = useQueryCache();
  const entry = cache.ensure(options);
  let state = await cache.refresh(entry);

  // An emptied entry is pending and still fresh, so the cache would answer "pending" again at once,
  // and the page would hang. Each turn waits on Go: on the read under way, else on a new one.
  while (state.status === "pending")
    state = await (entry.pending?.refreshCall ?? cache.fetch(entry));

  return state.data;
}
