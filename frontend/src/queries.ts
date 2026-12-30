/** The queries that read Go, one per RPC, and the keys that events and mutations refresh. */
import {
  defineQueryOptions,
  useMutation,
  useQuery,
  useQueryCache,
  type UseQueryOptions,
} from "@pinia/colada";

import * as agent from "@services/agent/service";
import * as almanac from "@services/almanac/service";
import * as app from "@services/app/service";
import * as editor from "@services/editor/service";
import * as git from "@services/git/service";
import * as health from "@services/health/service";
import * as mcp from "@services/mcp/service";
import * as patchcenter from "@services/patchcenter/service";
import * as publish from "@services/publish/service";
import * as search from "@services/search/service";
import * as terminal from "@services/terminal/service";
import * as visual from "@services/visual/service";
import * as wiki from "@services/wiki/service";
import * as workspace from "@services/workspace/service";
import type { Format } from "@internal/engine/game/models";
import type { BrowserSection, Canvas, Filter } from "@services/almanac/models";
import type { Site } from "@services/workspace/models";
import type { Coat } from "@services/visual/models";

/**
 * PICTURE_SIDES are the longest sides, in CSS pixels, the pages draw a picture at: an icon in a row or a card, a
 * picture in a canvas node, a detail box or a gallery, which the canvas may zoom, and a painting behind a band.
 */
export const PICTURE_SIDES = { icon: 64, picture: 256, painting: 1024 };

/**
 * fileUrl returns the address the page reads a file at, whole, or for a picture drawn no longer than the given side
 * in CSS pixels, at that side in the screen's pixels rounded up to a power of two. Go then decodes no more than the
 * page shows, and a picture drawn twice is read once.
 */
export function fileUrl(path: string, side?: number): string {
  const url = `/files?path=${encodeURIComponent(path)}`;

  return side ? `${url}&size=${2 ** Math.ceil(Math.log2(side * window.devicePixelRatio))}` : url;
}

/**
 * loadQuery reads a query outside a component, from the cache if it is fresh. A query with no answer yet always
 * gets one from Go: one a closing workspace emptied, and one whose read a refresh cancelled. It throws if Go fails.
 */
export async function loadQuery<T>(options: UseQueryOptions<T>): Promise<T | undefined> {
  const cache = useQueryCache();
  const entry = cache.ensure(options);
  let state = await cache.refresh(entry);

  // An emptied entry is pending and still fresh, so the cache would answer
  // "pending" again at once, with no pause for the page, until the entry went
  // stale. Each turn here waits on Go: the read under way, else a new one.
  while (state.status === "pending")
    state = await (entry.pending?.refreshCall ?? cache.fetch(entry));

  return state.data;
}

/** GIT_STATUS is the last part of the key of a repository's status. */
const GIT_STATUS = "status";

const KINDS = {
  files: ["file"],
  folders: ["folder"],
  places: ["place"],
  visuals: ["visual"],
  gits: ["git"],
  listings: ["listing"],
  reviews: ["review"],
} as const;

/** keys holds the query keys that events and mutations refresh. A kind's plural covers the whole kind. */
export const keys = {
  ...KINDS,
  settings: ["app", "settings"] as const,
  installs: ["workspace", "installs"] as const,
  workspaces: ["workspace", "workspaces"] as const,
  state: ["workspace", "state"] as const,
  file: (path: string) => [...KINDS.files, path] as const,
  folder: (dir: string) => [...KINDS.folders, dir] as const,
  place: (path: string) => [...KINDS.places, path] as const,
  roots: ["roots"] as const,
  visual: (path: string) => [...KINDS.visuals, path] as const,
  health: ["health"] as const,
  almanac: ["almanac"] as const,
  wiki: ["wiki"] as const,
  patch: ["patch"] as const,
  git: (dir: string) => [...KINDS.gits, dir] as const,
  repositoryWork: [...KINDS.gits, "repository-work"] as const,
  ownListings: [...KINDS.listings, "own"] as const,
  gitStatus: (dir: string) => [...KINDS.gits, dir, GIT_STATUS] as const,
  listing: (modId: string) => [...KINDS.listings, modId] as const,
  baseline: (path: string) => [...KINDS.reviews, "baseline", path] as const,
  editor: ["editor"] as const,
  search: ["search"] as const,
  shells: ["terminal", "shells"] as const,
  agents: ["agent"] as const,
  agentFiles: ["agent", "files"] as const,
};

export function isGitStatus(key: readonly unknown[]): boolean {
  return key.length === 3 && key[0] === KINDS.gits[0] && key[2] === GIT_STATUS;
}

export const versionQuery = defineQueryOptions({
  key: ["app", "version"],
  query: () => app.Version(),
});
export const settingsCatalogQuery = defineQueryOptions({
  key: ["app", "catalog"],
  query: () => app.ListSettings(),
});
export const settingsQuery = defineQueryOptions((workspaceId: string) => ({
  key: [...keys.settings, workspaceId],
  query: () => app.ReadSettings(workspaceId),
}));
export const updateQuery = defineQueryOptions({
  key: ["app", "update"],
  query: () => app.CheckUpdate(),
});
export const crashedQuery = defineQueryOptions({
  key: ["app", "crashed"],
  query: () => app.CrashedLastRun(),
});
export const configErrorQuery = defineQueryOptions({
  key: ["app", "config-error"],
  query: () => app.ConfigError(),
});

export const gamesQuery = defineQueryOptions({
  key: ["workspace", "games"],
  query: () => workspace.ListGames(),
});
export const installsQuery = defineQueryOptions((gameId: string) => ({
  key: [...keys.installs, gameId],
  query: () => workspace.ListInstalls(gameId),
}));
export const readyInstallsQuery = defineQueryOptions({
  key: [...keys.installs, "ready"],
  query: () => workspace.ListReadyInstalls(),
});
export const detectedInstallsQuery = defineQueryOptions((gameId: string) => ({
  key: ["workspace", "detected", gameId],
  query: () => workspace.DetectInstalls(gameId),
}));
export const workspacesQuery = defineQueryOptions({
  key: keys.workspaces,
  query: () => workspace.ListWorkspaces(),
});
export const releasesQuery = defineQueryOptions({
  key: ["app", "releases"],
  query: () => app.ListReleases(),
});
// The third-party notices, which a release build writes before it builds the frontend. Other builds have none.
const NOTICES = import.meta.glob<string>("../THIRD_PARTY_NOTICES.txt", {
  query: "?raw",
  import: "default",
});
export const noticesQuery = defineQueryOptions({
  key: ["app", "notices"],
  query: async () => (await Object.values(NOTICES)[0]?.()) ?? "",
});
export const stateQuery = defineQueryOptions({ key: keys.state, query: () => workspace.State() });
export function useRescan() {
  return useMutation({ mutation: (installId: string) => workspace.RescanInstall(installId) });
}

export const languagesQuery = defineQueryOptions((installId: string) => ({
  key: [...keys.installs, installId, "languages"],
  query: () => workspace.ListLanguages(installId),
}));
export const workshopModsQuery = defineQueryOptions((installId: string) => ({
  key: [...keys.installs, installId, "workshop"],
  query: () => workspace.ListWorkshopMods(installId),
}));
export const fileQuery = defineQueryOptions((path: string) => ({
  key: keys.file(path),
  query: () => workspace.Read(path),
}));
export const folderQuery = defineQueryOptions((dir: string) => ({
  key: keys.folder(dir),
  query: () => workspace.ListFolder(dir),
}));

export const reviewsQuery = defineQueryOptions({
  key: [...keys.reviews, "list"],
  query: () => workspace.ListReviews(),
});

/**
 * baselineQuery reads a file's baseline: its text before the agent's edits
 * that are not kept yet.
 */
export const baselineQuery = defineQueryOptions((path: string) => ({
  key: keys.baseline(path),
  query: () => workspace.Baseline(path),
}));

export const rootsQuery = defineQueryOptions({
  key: keys.roots,
  query: () => workspace.ListRoots(),
});
export const placeQuery = defineQueryOptions((path: string) => ({
  key: keys.place(path),
  query: () => workspace.Locate(path),
}));
export const headerQuery = defineQueryOptions((path: string) => ({
  key: [...keys.file(path), "header"],
  query: () => workspace.ReadHeader(path),
}));
/** ddsPicturesQuery lists the pictures Save as DDS saves for a picture or a folder. */
export const ddsPicturesQuery = defineQueryOptions((path: string) => ({
  key: [...keys.file(path), "dds-pictures"],
  query: () => visual.FindPictureFiles(path),
}));
export const copiesQuery = defineQueryOptions((path: string) => ({
  key: [...keys.file(path), "copies"],
  query: () => workspace.ListCopies(path),
}));
export const modFolderQuery = defineQueryOptions(
  ({ installId, dir, name }: { installId: string; dir: string; name: string }) => ({
    key: ["workspace", "mod-folder", installId, dir, name],
    query: () => workspace.ResolveModFolder(installId, dir, name),
  }),
);

export const coatsQuery = defineQueryOptions((path: string) => ({
  key: [...keys.visual(path), "coats"],
  query: () => visual.ListCoats(path),
}));
// A new pick shows the last answer until its own arrives, so the view never blanks.
export const coatQuery = defineQueryOptions(
  ({
    path,
    key,
    picks,
  }: {
    path: string;
    key: string;
    picks: Partial<Record<string, string>>;
  }) => ({
    key: [...keys.visual(path), "coat", key, picks],
    query: () => visual.ResolveCoat(path, key, picks),
    placeholderData: (previous: Coat | undefined) => previous,
  }),
);
export const colorsQuery = defineQueryOptions({
  key: [...keys.visuals, "colors"],
  query: () => visual.ListColors(),
});
export const texturesQuery = defineQueryOptions((role: string) => ({
  key: [...keys.visuals, "textures", role],
  query: () => visual.ListTextures(role),
}));
export const framesQuery = defineQueryOptions({
  key: [...keys.visuals, "frames"],
  query: () => visual.ListFrames(),
});

export const reportQuery = defineQueryOptions((order: string[]) => ({
  key: [...keys.health, "report", order],
  query: () => health.BuildReport(order),
}));
export const checksQuery = defineQueryOptions({
  key: [...keys.health, "checks"],
  query: () => health.ListChecks(),
});
export const severitiesQuery = defineQueryOptions({
  key: [...keys.health, "severities"],
  query: () => health.ListSeverities(),
});

/** Returns the rows of the severities, and the lookup of one by its key. */
export function useSeverities() {
  const { data: severities } = useQuery(severitiesQuery);

  return {
    severities,
    findSeverity: (key: string | undefined) => severities.value?.find((row) => row.key === key),
  };
}

export const topicsQuery = defineQueryOptions({
  key: [...keys.health, "topics"],
  query: () => health.ListTopics(),
});
export const overviewQuery = defineQueryOptions({
  key: [...keys.health, "overview"],
  query: () => health.ListOverview(),
});
export const errorLogQuery = defineQueryOptions({
  key: [...keys.health, "errorlog"],
  query: () => health.ListErrorLog(),
});
export const comparedQuery = defineQueryOptions(({ left, right }: { left: Site; right: Site }) => ({
  key: [...keys.health, "compared", left, right],
  query: () => health.CompareStatements(left, right),
}));
export const snippetsQuery = defineQueryOptions((sites: Site[]) => ({
  key: [...keys.health, "snippets", sites],
  query: () => health.ListSnippets(sites),
}));
export const readersQuery = defineQueryOptions((key: string) => ({
  key: [...keys.health, "readers", key],
  query: () => health.ListReaders(key),
}));

export const defaultsQuery = defineQueryOptions({
  key: [...keys.almanac, "defaults"],
  query: () => almanac.Defaults(),
});
// A new subject or filter shows the last canvas until its own arrives, so the view never blanks.
export const canvasQuery = defineQueryOptions(
  ({ subject, filter }: { subject: string; filter: Filter }) => ({
    key: [...keys.almanac, "canvas", subject, filter],
    query: () => almanac.BuildCanvas(subject, filter),
    placeholderData: (previous: Canvas | undefined) => previous,
  }),
);
export const detailQuery = defineQueryOptions((id: string) => ({
  key: [...keys.almanac, "detail", id],
  query: () => almanac.BuildDetail(id),
}));
export const browserTabsQuery = defineQueryOptions({
  key: [...keys.almanac, "browser-tabs"],
  query: () => almanac.ListBrowserTabs(),
});
/** Lists a tab's groups, with the subjects of the open ones. The last answer stays while the next loads. */
export const browserQuery = defineQueryOptions(
  ({
    kinds,
    search,
    subject,
    open,
  }: {
    kinds: string[];
    search: string;
    subject: string;
    open: string[];
  }) => ({
    key: [...keys.almanac, "browser", kinds, search, subject, open],
    query: () => almanac.ListBrowser(kinds, search, subject, open),
    placeholderData: (previous: BrowserSection[] | null | undefined) => previous,
  }),
);
export const ownSubjectsQuery = defineQueryOptions({
  key: [...keys.almanac, "own"],
  query: () => almanac.ListOwnSubjects(),
});

export const legendQuery = defineQueryOptions({
  key: ["app", "legend"],
  query: () => editor.ListLegend(),
});
export const indentationQuery = defineQueryOptions((path: string) => ({
  key: [...keys.file(path), "indentation"],
  query: () => editor.DescribeIndentation(path),
}));
// The outline shares the Visual view's key, so it is read again each time the editor sends Go the text.
export const outlineQuery = defineQueryOptions((path: string) => ({
  key: [...keys.visual(path), "outline"],
  query: () => editor.ListDocumentSymbols(path),
}));
export const symbolsQuery = defineQueryOptions(
  ({ query, localization }: { query: string; localization: boolean }) => ({
    key: [...keys.editor, "symbols", query, localization],
    query: () => editor.FindSymbols(query, localization, 50),
  }),
);
export const textColorsQuery = defineQueryOptions(
  ({ path, format, text, line }: { path: string; format: Format; text: string; line: number }) => ({
    key: [...keys.editor, "colors", path, format, text, line],
    query: () => editor.ColorText(path, format, text, line),
  }),
);

export const fileSearchQuery = defineQueryOptions(
  ({ query, limit }: { query: string; limit: number }) => ({
    key: [...keys.search, "files", query, limit],
    query: () => search.SearchFiles(query, limit),
  }),
);

export const wikiPagesQuery = defineQueryOptions((path: string) => ({
  key: [...keys.wiki, "pages", path],
  query: () => wiki.FindPages(path),
}));
export const wikiPageQuery = defineQueryOptions((title: string) => ({
  key: [...keys.wiki, "page", title],
  query: () => wiki.ReadPage(title),
}));
export const wikiSearchQuery = defineQueryOptions((term: string) => ({
  key: [...keys.wiki, "search", term],
  query: () => wiki.SearchPages(term),
}));
export const patchesQuery = defineQueryOptions({
  key: [...keys.patch, "patches"],
  query: () => patchcenter.ListPatches(),
});
export const tiesQuery = defineQueryOptions({
  key: [...keys.patch, "ties"],
  query: () => patchcenter.ListTies(),
});
export const patchQuery = defineQueryOptions((version: string) => ({
  key: [...keys.patch, "version", version],
  query: () => patchcenter.FindPatch(version),
}));
export const lexiconQuery = defineQueryOptions(
  ({ database, start = "", end = "" }: { database: string; start?: string; end?: string }) => ({
    key: [...keys.editor, "lexicon", database, start, end],
    query: () => editor.BuildLexicon(database, start, end),
  }),
);
export const lexiconKeyQuery = defineQueryOptions(
  ({ database, key }: { database: string; key: string }) => ({
    key: [...keys.editor, "lexicon-key", database, key],
    query: () => editor.DescribeLexiconKey(database, key),
  }),
);
export const lexiconDatabasesQuery = defineQueryOptions({
  key: [...keys.editor, "lexicon-databases"],
  query: () => editor.ListLexiconDatabases(),
});

export const gitInstalledQuery = defineQueryOptions({
  key: ["app", "git"],
  query: () => git.IsInstalled(),
});
export const repositoriesQuery = defineQueryOptions({
  key: [...keys.gits, "repositories"],
  query: () => git.ListRepositories(),
});
export const gitStatusQuery = defineQueryOptions((dir: string) => ({
  key: keys.gitStatus(dir),
  query: () => git.ReadStatus(dir),
}));
export const refsQuery = defineQueryOptions((dir: string) => ({
  key: [...keys.git(dir), "refs"],
  query: () => git.ListRefs(dir),
}));
export const commitsQuery = defineQueryOptions(
  ({ dir, refs, limit }: { dir: string; refs: string[]; limit: number }) => ({
    key: [...keys.git(dir), "commits", refs, limit],
    query: () => git.ListCommits(dir, limit, refs),
  }),
);
export const commitFilesQuery = defineQueryOptions(
  ({ dir, hash }: { dir: string; hash: string }) => ({
    key: [...keys.git(dir), "commit", hash],
    query: () => git.ListCommitFiles(dir, hash),
  }),
);
/** repositoryWorkQuery reads the status and last commit of each of the given repositories. */
export const repositoryWorkQuery = defineQueryOptions((roots: string[]) => ({
  key: [...keys.repositoryWork, roots],
  query: () =>
    Promise.all(
      roots.map(async (dir) => ({
        status: await loadQuery(gitStatusQuery(dir)),
        commit: (await loadQuery(commitsQuery({ dir, refs: [], limit: 1 })))?.[0],
      })),
    ),
}));
export const gitFileQuery = defineQueryOptions(
  ({ dir, revision, path }: { dir: string; revision: string; path: string }) => ({
    key: [...keys.git(dir), "file", revision, path],
    query: () => git.ReadFile(dir, revision, path),
  }),
);

export const shellsQuery = defineQueryOptions({
  key: keys.shells,
  query: () => terminal.ListShells(),
});
export const installedShellsQuery = defineQueryOptions({
  key: ["terminal", "installed-shells"],
  query: () => terminal.ListInstalledShells(),
});
export const shellVariablesQuery = defineQueryOptions({
  key: ["terminal", "shell-variables"],
  query: () => terminal.ListShellVariables(),
});

// The access is the tools server's address and access token.
export const agentsQuery = defineQueryOptions({
  key: [...keys.agents, "list"],
  query: () => agent.ListAgents(),
});
export const agentFilesQuery = defineQueryOptions({
  key: keys.agentFiles,
  query: () => agent.ListAgentFiles(),
});
export const nodeQuery = defineQueryOptions({
  key: [...keys.agents, "node"],
  query: () => agent.DescribeNode(),
});
export const toolPromptsQuery = defineQueryOptions({
  key: ["mcp", "tool-prompts"],
  query: () => mcp.ListToolPrompts(),
});
export const toolsQuery = defineQueryOptions({
  key: ["mcp", "tools"],
  query: () => mcp.ListTools(),
});
export const accessQuery = defineQueryOptions({
  key: ["mcp", "access"],
  query: () => mcp.ResolveAccess(),
});

// A listing's key is "" for the mod's own listing.
export const listingsQuery = defineQueryOptions((modId: string) => ({
  key: [...keys.listing(modId), "listings"],
  query: () => publish.ListListings(modId),
}));
export const listingQuery = defineQueryOptions(
  ({ modId, key }: { modId: string; key: string }) => ({
    key: [...keys.listing(modId), "listing", key],
    query: () => publish.ReadListing(modId, key),
  }),
);
export const ownListingsQuery = defineQueryOptions((modIds: string[]) => ({
  key: [...keys.ownListings, modIds],
  query: () => Promise.all(modIds.map((modId) => publish.ReadListing(modId, ""))),
}));
export const uploadQuery = defineQueryOptions(({ modId, key }: { modId: string; key: string }) => ({
  key: [...keys.listing(modId), "upload", key],
  query: () => publish.ListUpload(modId, key),
}));
export const ignoreQuery = defineQueryOptions((modId: string) => ({
  key: [...keys.listing(modId), "ignore"],
  query: () => publish.ReadIgnore(modId),
}));
export const comparisonQuery = defineQueryOptions(
  ({ modId, key }: { modId: string; key: string }) => ({
    key: [...keys.listing(modId), "comparison", key],
    query: () => publish.CompareUpload(modId, key),
  }),
);
/** useComparison returns a mutation that asks Steam again about a listing's item. */
export function useComparison() {
  const cache = useQueryCache();

  return useMutation({
    mutation: ({ modId, key }: { modId: string; key: string }) => publish.FetchItem(modId, key),
    onSuccess: (comparison, variables) =>
      cache.setQueryData(comparisonQuery(variables).key, comparison),
  });
}

export const comparedFileQuery = defineQueryOptions(
  ({ modId, key, relativePath }: { modId: string; key: string; relativePath: string }) => ({
    key: [...keys.listing(modId), "file", key, relativePath],
    query: () => publish.CompareFile(modId, key, relativePath),
  }),
);
export const changeNotesQuery = defineQueryOptions(
  ({ modId, key }: { modId: string; key: string }) => ({
    key: [...keys.listing(modId), "change-notes", key],
    query: () => publish.ListChangeNotes(modId, key),
  }),
);
export const dlcQuery = defineQueryOptions({
  key: [...keys.listings, "dlc"],
  query: () => publish.ListDLC(),
});
export const tagsQuery = defineQueryOptions({
  key: [...keys.listings, "tags"],
  query: () => publish.ListTags(),
});
export const ignoreRulesQuery = defineQueryOptions({
  key: [...keys.listings, "ignore-rules"],
  query: () => publish.ListIgnoreRules(),
});
export const steamStatusQuery = defineQueryOptions({
  key: [...keys.listings, "steam"],
  query: () => publish.DescribeSteam(),
});
export const htmlQuery = defineQueryOptions((bbcode: string) => ({
  key: [...keys.listings, "html", bbcode],
  query: () => publish.ToHTML(bbcode),
}));
export const bbcodeQuery = defineQueryOptions((html: string) => ({
  key: [...keys.listings, "bbcode", html],
  query: () => publish.ToBBCode(html),
}));
