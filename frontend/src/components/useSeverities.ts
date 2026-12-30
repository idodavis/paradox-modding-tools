import { useQuery } from "@pinia/colada";

import { severitiesQuery } from "@/queries/health";

/** Returns the rows of the severities, and the lookup of one by its key. */
export function useSeverities() {
  const { data: severities } = useQuery(severitiesQuery);

  function findSeverity(key: string | undefined) {
    return severities.value?.find((row) => row.key === key);
  }

  return { severities, findSeverity };
}
