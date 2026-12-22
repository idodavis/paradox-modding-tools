import { writeCssColor } from "@/lib/color";
import { findRootOf } from "@/lib/path";
import type { Root } from "@internal/files";
import type { OpenWorkspace } from "@services/workspace";

/** The origin of the game's own files, which is Go's files.OriginVanilla. */
export const ORIGIN_VANILLA = "vanilla";

/** The origin of a file in the agent folder, which is Go's workspace.OriginAgentFolder. */
export const ORIGIN_AGENT_FOLDER = "agentFolder";

/**
 * Returns what a workspace shows of an origin: its name, its origin color as CSS draws it, and
 * whether PMT may change its files. An origin the workspace has no longer, and any while no
 * workspace is open, has "" for each.
 */
export function describeOrigin(openWorkspace: OpenWorkspace | null | undefined, origin: string) {
  if (openWorkspace != null && origin === ORIGIN_VANILLA) {
    return {
      name: openWorkspace.install.name,
      color: writeCssColor(openWorkspace.gameColor || "var(--game)"),
      isReadOnly: true,
    };
  }
  if (openWorkspace != null && origin === ORIGIN_AGENT_FOLDER) {
    return {
      name: "Agent folder",
      color: writeCssColor(openWorkspace.agentFolderColor || "var(--fg-3)"),
      isReadOnly: false,
    };
  }

  const mod = openWorkspace?.mods?.find((other) => other.id === origin);

  return {
    name: mod?.name ?? "",
    color: mod === undefined ? "" : writeCssColor(mod.color),
    isReadOnly: mod?.isExternal ?? false,
  };
}

/**
 * Returns what a workspace shows of a path in one of its roots: its origin, as describeOrigin has
 * it, and its relative path in that root. A path in none has no answer.
 */
export function describePath(
  openWorkspace: OpenWorkspace | null | undefined,
  roots: Root[],
  path: string,
) {
  const found = findRootOf(roots, path);

  return (
    found && {
      ...describeOrigin(openWorkspace, found.root.origin),
      relativePath: found.names.join("/"),
    }
  );
}

/** Returns where a file or a folder is in words: its origin's name, then its relative path. */
export function joinPlace(originName: string, relativePath: string) {
  return [originName, relativePath].filter(Boolean).join(" › ");
}

/** Returns the mods of a workspace that are the user's own, which PMT may change, in load order. */
export function listOwnMods(openWorkspace: OpenWorkspace | null | undefined) {
  return (openWorkspace?.mods ?? []).filter((mod) => !mod.isExternal);
}

/**
 * Returns the origins of a workspace: its mods in load order, its agent folder where it has one,
 * then the game's own files.
 */
export function listOrigins(openWorkspace: OpenWorkspace | null | undefined) {
  if (openWorkspace == null) {
    return [];
  }

  return [
    ...(openWorkspace.mods ?? []).map((mod) => mod.id),
    ...(openWorkspace.agentFolder === "" ? [] : [ORIGIN_AGENT_FOLDER]),
    ORIGIN_VANILLA,
  ];
}
