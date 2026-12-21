import { writeCssColor } from "@/lib/color";
import { listNamesWithin } from "@/lib/path";
import type { Root } from "@internal/files";
import type { OpenWorkspace } from "@services/workspace";

/** The origin of the game's own files, which is Go's files.OriginVanilla. */
export const ORIGIN_VANILLA = "vanilla";

/** The origin of a file in the agent folder, which is Go's workspace.OriginAgentFolder. */
export const ORIGIN_AGENT_FOLDER = "agentFolder";

/**
 * Returns what a workspace shows of an origin: its name, its origin color as CSS draws it, and
 * whether PMT may change its files. An origin the workspace has no longer has "" for each.
 */
export function describeOrigin(openWorkspace: OpenWorkspace, origin: string) {
  if (origin === ORIGIN_VANILLA) {
    return {
      name: openWorkspace.install.name,
      color: writeCssColor(openWorkspace.gameColor || "var(--game)"),
      isReadOnly: true,
    };
  }
  if (origin === ORIGIN_AGENT_FOLDER) {
    return {
      name: "Agent folder",
      color: writeCssColor(openWorkspace.agentFolderColor || "var(--fg-3)"),
      isReadOnly: false,
    };
  }

  const mod = openWorkspace.mods?.find((other) => other.id === origin);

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
export function describePath(openWorkspace: OpenWorkspace, roots: Root[], path: string) {
  for (const root of roots) {
    const names = listNamesWithin(root.folder, path);

    if (names !== undefined) {
      return { ...describeOrigin(openWorkspace, root.origin), relativePath: names.join("/") };
    }
  }

  return undefined;
}
