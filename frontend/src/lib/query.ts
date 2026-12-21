import { useQueryCache } from "@pinia/colada";
import type { UseQueryOptions } from "@pinia/colada";

/**
 * Returns a query's answer where no component reads it, as in a guard of the router: the one the
 * page has while it is fresh, else Go's. It is undefined where the query fails.
 */
export async function readQuery<Answer>(options: UseQueryOptions<Answer>) {
  const queryCache = useQueryCache();

  return queryCache.refresh(queryCache.ensure(options)).then(
    ({ data }) => data,
    () => undefined,
  );
}
