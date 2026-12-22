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

/**
 * Returns whether a mutation was done, for a caller that goes on only where it was. A refusal is
 * not thrown on, since the mutation has said it.
 */
export function didSettle(mutation: Promise<unknown>) {
  return mutation.then(
    () => true,
    () => false,
  );
}
