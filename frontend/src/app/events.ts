import { useQueryCache, type EntryKey } from "@pinia/colada";
import { Events } from "@wailsio/runtime";
import { nextTick } from "vue";

import { AGENT_QUERY_KEYS } from "@/queries/agent";
import { ALMANAC_QUERY_KEYS } from "@/queries/almanac";
import { APP_QUERY_KEYS } from "@/queries/app";
import { EDITOR_QUERY_KEYS } from "@/queries/editor";
import { GIT_QUERY_KEYS } from "@/queries/git";
import { HEALTH_QUERY_KEYS } from "@/queries/health";
import { MCP_QUERY_KEYS } from "@/queries/mcp";
import { PATCHCENTER_QUERY_KEYS } from "@/queries/patchcenter";
import { PUBLISH_QUERY_KEYS } from "@/queries/publish";
import { SEARCH_QUERY_KEYS } from "@/queries/search";
import { TERMINAL_QUERY_KEYS } from "@/queries/terminal";
import { VISUAL_QUERY_KEYS } from "@/queries/visual";
import { WIKI_QUERY_KEYS } from "@/queries/wiki";
import { WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import type { FileChange } from "@services/workspace/models";

/** The queries that depend on the open workspace. */
const WORKSPACE_KEYS: readonly EntryKey[] = [
  WORKSPACE_QUERY_KEYS.state(),
  WORKSPACE_QUERY_KEYS.roots(),
  WORKSPACE_QUERY_KEYS.files(),
  WORKSPACE_QUERY_KEYS.folders(),
  WORKSPACE_QUERY_KEYS.places(),
  WORKSPACE_QUERY_KEYS.copies(),
  EDITOR_QUERY_KEYS.indentations(),
  VISUAL_QUERY_KEYS.root,
  EDITOR_QUERY_KEYS.outlines(),
  // The report takes up to a minute, and what git says does not wait for it.
  GIT_QUERY_KEYS.repositories(),
  HEALTH_QUERY_KEYS.root,
  ALMANAC_QUERY_KEYS.root,
  WIKI_QUERY_KEYS.root,
  PATCHCENTER_QUERY_KEYS.root,
  PUBLISH_QUERY_KEYS.root,
  WORKSPACE_QUERY_KEYS.reviews(),
  EDITOR_QUERY_KEYS.symbols(),
  EDITOR_QUERY_KEYS.databases(),
  EDITOR_QUERY_KEYS.textColors(),
  EDITOR_QUERY_KEYS.lexicons(),
  SEARCH_QUERY_KEYS.root,
  AGENT_QUERY_KEYS.files(),
];

/** The queries each section of config.json feeds. */
const SECTIONS: Record<string, readonly EntryKey[]> = {
  // Two of the settings change what a folder lists, and the event does not say which one changed.
  settings: [
    APP_QUERY_KEYS.settings(),
    // A workspace's record holds its own values.
    WORKSPACE_QUERY_KEYS.workspaces(),
    WORKSPACE_QUERY_KEYS.folders(),
    // One of the settings is the port of PMT's tools.
    MCP_QUERY_KEYS.access(),
  ],
  workspaces: [
    WORKSPACE_QUERY_KEYS.workspaces(),
    WORKSPACE_QUERY_KEYS.state(),
    WORKSPACE_QUERY_KEYS.roots(),
    GIT_QUERY_KEYS.repositories(),
    HEALTH_QUERY_KEYS.root,
    PATCHCENTER_QUERY_KEYS.root,
    PUBLISH_QUERY_KEYS.root,
    AGENT_QUERY_KEYS.files(),
  ],
  installs: [WORKSPACE_QUERY_KEYS.installs(), WORKSPACE_QUERY_KEYS.state()],
};

/** What an event makes stale, from its data. */
interface EventRow<E extends keyof Events.CustomEvents> {
  stale: (data: Events.CustomEvents[E]) => readonly EntryKey[];
  /**
   * The queries whose data is emptied and not asked for again: it belongs to a workspace that is
   * gone, and the next one to open would answer.
   */
  forgets?: readonly EntryKey[];
}

/** Each event Go sends that makes queries stale. */
const EVENTS: { [E in keyof Events.CustomEvents]?: EventRow<E> } = {
  "app:config-changed": {
    stale: (section) => (section ? (SECTIONS[section] ?? []) : Object.values(SECTIONS).flat()),
  },
  "app:layout-changed": { stale: () => [APP_QUERY_KEYS.layout()] },
  "app:jobs-changed": { stale: () => [APP_QUERY_KEYS.jobs()] },
  // The list says what changed since a workspace was last left, which Home shows at once.
  "workspace:opened": { stale: () => [WORKSPACE_QUERY_KEYS.workspaces(), ...WORKSPACE_KEYS] },
  // The state is read with no workspace open too. Go gives it once the next one has opened, if any.
  "workspace:closed": { stale: () => [WORKSPACE_QUERY_KEYS.state()], forgets: WORKSPACE_KEYS },
  "workspace:install-scanned": {
    stale: () => [WORKSPACE_QUERY_KEYS.installs(), WORKSPACE_QUERY_KEYS.state()],
  },
  "workspace:file-changed": { stale: listFileKeys },
  "workspace:order-changed": { stale: () => [WORKSPACE_QUERY_KEYS.roots(), ...listFileKeys([])] },
  "workspace:text-changed": {
    stale: (path) => [
      EDITOR_QUERY_KEYS.indentation(path),
      EDITOR_QUERY_KEYS.outline(path),
      VISUAL_QUERY_KEYS.coats(path),
    ],
  },
  // The explorer reads the status as the event comes, so it goes stale first. Home's
  // reads of the repositories go last, after the reads they are made of.
  "git:changed": {
    stale: (dir) => [
      GIT_QUERY_KEYS.status(dir),
      GIT_QUERY_KEYS.history(dir),
      GIT_QUERY_KEYS.repositoryList(),
      GIT_QUERY_KEYS.repositoryWork(),
    ],
  },
  "publish:listing-changed": {
    stale: (modId) => [PUBLISH_QUERY_KEYS.mod(modId), PUBLISH_QUERY_KEYS.modUploads(modId)],
  },
  "workspace:review-changed": {
    stale: (path) => [WORKSPACE_QUERY_KEYS.reviewList(), WORKSPACE_QUERY_KEYS.baseline(path)],
  },
  "wiki:updated": { stale: () => [WIKI_QUERY_KEYS.root, PATCHCENTER_QUERY_KEYS.root] },
  "patchcenter:updated": {
    stale: () => [
      PATCHCENTER_QUERY_KEYS.root,
      HEALTH_QUERY_KEYS.root,
      EDITOR_QUERY_KEYS.root,
      WORKSPACE_QUERY_KEYS.workspaces(),
    ],
  },
  "health:error-log-changed": { stale: () => [HEALTH_QUERY_KEYS.errorLog()] },
  // The log of a run may name the version of a game that was updated.
  "workspace:game-exited": {
    stale: () => [
      WORKSPACE_QUERY_KEYS.installs(),
      WORKSPACE_QUERY_KEYS.state(),
      WORKSPACE_QUERY_KEYS.workspaces(),
    ],
  },
  "terminal:shell-started": { stale: () => [TERMINAL_QUERY_KEYS.shells()] },
  "terminal:shell-exited": { stale: () => [TERMINAL_QUERY_KEYS.shells()] },
  "agent:changed": { stale: () => [AGENT_QUERY_KEYS.root] },
  // An agent's row holds the text that registers PMT's tools with it, with the token in it.
  "mcp:access-token-created": {
    stale: () => [MCP_QUERY_KEYS.access(), AGENT_QUERY_KEYS.agents()],
  },
};

/** Returns the queries that changed files of the workspace make stale. */
function listFileKeys(changes: FileChange[] | null): EntryKey[] {
  const isPlain = !!changes?.length && changes.every(({ plain }) => plain);

  return [
    WORKSPACE_QUERY_KEYS.files(),
    // The explorer reads these two from the cache soon after.
    WORKSPACE_QUERY_KEYS.folders(),
    GIT_QUERY_KEYS.statuses(),
    // A file made or deleted moves the places of its copies too, and the event names it alone.
    WORKSPACE_QUERY_KEYS.places(),
    EDITOR_QUERY_KEYS.indentations(),
    AGENT_QUERY_KEYS.files(),
    SEARCH_QUERY_KEYS.root,
    ...(changes?.some(({ root }) => root)
      ? [WORKSPACE_QUERY_KEYS.roots(), GIT_QUERY_KEYS.repositories()]
      : []),
    GIT_QUERY_KEYS.repositoryWork(),
    ...(isPlain ? [] : listIndexKeys(changes)),
  ];
}

/** Returns the queries of what Go knows of the mods, which no file outside them changes. */
function listIndexKeys(changes: FileChange[] | null): EntryKey[] {
  return [
    WORKSPACE_QUERY_KEYS.copies(),
    VISUAL_QUERY_KEYS.root,
    EDITOR_QUERY_KEYS.outlines(),
    HEALTH_QUERY_KEYS.root,
    ALMANAC_QUERY_KEYS.root,
    PATCHCENTER_QUERY_KEYS.root,
    EDITOR_QUERY_KEYS.symbols(),
    EDITOR_QUERY_KEYS.databases(),
    EDITOR_QUERY_KEYS.lexicons(),
    // A listing is files of its mod too.
    ...(changes?.some(({ descriptor }) => descriptor)
      ? [WORKSPACE_QUERY_KEYS.workspaces(), PUBLISH_QUERY_KEYS.root]
      : [PUBLISH_QUERY_KEYS.uploads(), PUBLISH_QUERY_KEYS.mods()]),
  ];
}

/** Subscribes to every event in the table. */
export function subscribeEvents(): void {
  const cache = useQueryCache();
  for (const [event, { stale, forgets }] of Object.entries(EVENTS) as [
    keyof Events.CustomEvents,
    EventRow<keyof Events.CustomEvents>,
  ][]) {
    Events.On(event, ({ data }) => {
      forgets?.forEach((key) => forget(cache, key));
      void refresh(cache, stale(data));
    });
  }
}

/**
 * Reads again the cached queries under each key in turn, once the key before it is read and drawn.
 * So what an earlier answer takes off the page, such as a removed mod's card, no longer asks Go.
 */
async function refresh(
  cache: ReturnType<typeof useQueryCache>,
  affected: readonly EntryKey[],
): Promise<void> {
  for (const key of affected) {
    await cache.invalidateQueries({ key });
    await nextTick();
  }
}

/** Empties the data of every cached query under a key, and drops what its read under way will answer. */
function forget(cache: ReturnType<typeof useQueryCache>, key: EntryKey): void {
  for (const entry of cache.getEntries({ key })) {
    cache.cancel(entry);
    cache.setEntryState(entry, { status: "pending", data: undefined, error: null });
  }
}
