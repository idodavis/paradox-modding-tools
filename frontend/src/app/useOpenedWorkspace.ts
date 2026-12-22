import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import * as origin from "@/lib/origin";
import { openWorkspaceQuery, rootsQuery } from "@/queries/workspace";

/**
 * Returns the open workspace, and what it shows of its origins and of the paths in its roots.
 * While none is open, each answers as for an origin or a path that no workspace has.
 */
export function useOpenedWorkspace() {
  const { data: openWorkspace } = useQuery(openWorkspaceQuery);
  const workspaceId = computed(() => openWorkspace.value?.id ?? "");
  const { data: roots } = useQuery(() => ({ ...rootsQuery, enabled: openWorkspace.value != null }));
  const ownMods = computed(() => origin.listOwnMods(openWorkspace.value));
  const origins = computed(() => origin.listOrigins(openWorkspace.value));

  function describeOrigin(id: string) {
    return origin.describeOrigin(openWorkspace.value, id);
  }

  function describePath(path: string) {
    return origin.describePath(openWorkspace.value, roots.value ?? [], path);
  }

  /** Returns where a path is in words, as joinPlace has it, and the path itself outside the roots. */
  function describePlace(path: string) {
    const found = describePath(path);

    return found === undefined ? path : origin.joinPlace(found.name, found.relativePath);
  }

  return {
    openWorkspace,
    workspaceId,
    ownMods,
    origins,
    describeOrigin,
    describePath,
    describePlace,
  };
}
