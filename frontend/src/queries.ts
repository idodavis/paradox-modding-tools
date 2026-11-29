/** The queries that read Go, one per RPC, and the keys that events and mutations refresh. */
import { defineQueryOptions, useMutation, useQuery, useQueryCache, type UseQueryOptions } from "@pinia/colada";

import * as agent from "@services/agent/service";
import * as almanac from "@services/almanac/service";
import * as app from "@services/app/service";
import * as draw from "@services/draw/service";
import * as git from "@services/git/service";
import * as health from "@services/health/service";
import * as lsp from "@services/lsp/service";
import * as mcp from "@services/mcp/service";
import * as patch from "@services/patch/service";
import * as search from "@services/search/service";
import * as steam from "@services/steam/service";
import * as terminal from "@services/terminal/service";
import * as wiki from "@services/wiki/service";
import * as workspace from "@services/workspace/service";
import type { Format } from "@internal/files/models";
import type { Type } from "@internal/lang/models";
import type { Canvas, CatalogSection, Filter } from "@services/almanac/models";
import type { Coat, PictureList, States } from "@services/draw/models";
import type { Site } from "@services/lsp/models";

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
  while (state.status === "pending") state = await (entry.pending?.refreshCall ?? cache.fetch(entry));
  return state.data;
}

/** GIT_STATUS is the last part of the key of a repository's status. */
const GIT_STATUS = "status";

const KINDS = {
  files: ["file"],
  folders: ["folder"],
  places: ["place"],
  draws: ["draw"],
  gits: ["git"],
  releases: ["release"],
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
  draw: (path: string) => [...KINDS.draws, path] as const,
  health: ["health"] as const,
  almanac: ["almanac"] as const,
  wiki: ["wiki"] as const,
  patch: ["patch"] as const,
  git: (dir: string) => [...KINDS.gits, dir] as const,
  repositoryWork: [...KINDS.gits, "repository-work"] as const,
  ownListings: [...KINDS.releases, "own"] as const,
  gitStatus: (dir: string) => [...KINDS.gits, dir, GIT_STATUS] as const,
  release: (modId: string) => [...KINDS.releases, modId] as const,
  baseline: (path: string) => [...KINDS.reviews, "baseline", path] as const,
  lsp: ["lsp"] as const,
  search: ["search"] as const,
  shells: ["terminal", "shells"] as const,
  agents: ["agent"] as const,
  agentFiles: ["agent", "files"] as const,
};

export function isGitStatus(key: readonly unknown[]): boolean {
  return key.length === 3 && key[0] === KINDS.gits[0] && key[2] === GIT_STATUS;
}

export const versionQuery = defineQueryOptions({ key: ["app", "version"], query: () => app.Version() });
export const settingsCatalogQuery = defineQueryOptions({
  key: ["app", "catalog"],
  query: () => app.ListSettings(),
});
export const settingsQuery = defineQueryOptions((workspaceId: string) => ({
  key: [...keys.settings, workspaceId],
  query: () => app.ReadSettings(workspaceId),
}));
export const updateQuery = defineQueryOptions({ key: ["app", "update"], query: () => app.CheckUpdate() });
export const crashedQuery = defineQueryOptions({ key: ["app", "crashed"], query: () => app.CrashedLastRun() });
export const configFaultQuery = defineQueryOptions({ key: ["app", "config-fault"], query: () => app.ConfigFault() });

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
export const releasesQuery = defineQueryOptions({ key: ["app", "releases"], query: () => app.ListReleases() });
// The third-party notices, which a release build writes before it builds the frontend. Other builds have none.
const NOTICES = import.meta.glob<string>("../THIRD_PARTY_NOTICES.txt", { query: "?raw", import: "default" });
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

export const rootsQuery = defineQueryOptions({ key: keys.roots, query: () => workspace.ListRoots() });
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
  query: () => draw.FindPictureFiles(path),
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

export const drawablesQuery = defineQueryOptions((path: string) => ({
  key: [...keys.draw(path), "drawables"],
  query: () => draw.ListDrawables(path),
}));
export const windowQuery = defineQueryOptions(({ path, name }: { path: string; name: string }) => ({
  key: [...keys.draw(path), "window", name],
  query: () => draw.ResolveWindow(path, name),
}));
// A new pick shows the last answer until its own arrives, so the view never blanks.
export const statesQuery = defineQueryOptions(
  ({ path, name, picks }: { path: string; name: string; picks: Record<string, string> }) => ({
    key: [...keys.draw(path), "states", name, picks],
    query: () => draw.EvaluateStates(path, name, picks),
    placeholderData: (previous: States | undefined) => previous,
  }),
);
export const coatQuery = defineQueryOptions(
  ({ path, name, picks }: { path: string; name: string; picks: Record<string, string> }) => ({
    key: [...keys.draw(path), "coat", name, picks],
    query: () => draw.ResolveCoat(path, name, picks),
    placeholderData: (previous: Coat | undefined) => previous,
  }),
);
export const colorsQuery = defineQueryOptions({ key: [...keys.draws, "colors"], query: () => draw.ListColors() });
export const texturesQuery = defineQueryOptions((role: string) => ({
  key: [...keys.draws, "textures", role],
  query: () => draw.ListTextures(role),
}));
export const framesQuery = defineQueryOptions({ key: [...keys.draws, "frames"], query: () => draw.ListFrames() });
export const picturesQuery = defineQueryOptions(({ path, list }: { path: string; list: PictureList }) => ({
  key: [...keys.draws, "pictures", path, list.database, list.name, list.type, list.field, list.argument, list.folder],
  query: () => draw.ListPictures(path, list),
}));

export const reportQuery = defineQueryOptions((order: string[]) => ({
  key: [...keys.health, "report", order],
  query: () => health.BuildReport(order),
}));
export const codesQuery = defineQueryOptions({ key: [...keys.health, "codes"], query: () => health.ListCodes() });
export const levelsQuery = defineQueryOptions({ key: [...keys.health, "levels"], query: () => health.ListLevels() });

/**
 * useLevels returns Health's levels and the lookup of one by its id. The
 * lookup finds none for an id no level has.
 */
export function useLevels() {
  const { data: levels } = useQuery(levelsQuery);
  return { levels, findLevel: (id: string | undefined) => levels.value?.find((level) => level.id === id) };
}
export const topicsQuery = defineQueryOptions({ key: [...keys.health, "topics"], query: () => health.ListTopics() });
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
export const canvasQuery = defineQueryOptions(({ subject, filter }: { subject: string; filter: Filter }) => ({
  key: [...keys.almanac, "canvas", subject, filter],
  query: () => almanac.BuildCanvas(subject, filter),
  placeholderData: (previous: Canvas | undefined) => previous,
}));
export const detailQuery = defineQueryOptions((id: string) => ({
  key: [...keys.almanac, "detail", id],
  query: () => almanac.BuildDetail(id),
}));
export const catalogsQuery = defineQueryOptions({
  key: [...keys.almanac, "catalogs"],
  query: () => almanac.ListCatalogs(),
});
/** catalogQuery answers a tab's groups, with the rows of the open ones; the last answer stays while the next loads. */
export const catalogQuery = defineQueryOptions(
  ({ types, query, subject, open }: { types: Type[]; query: string; subject: string; open: string[] }) => ({
    key: [...keys.almanac, "catalog", types, query, subject, open],
    query: () => almanac.ListCatalog(types, query, subject, open),
    placeholderData: (previous: CatalogSection[] | null | undefined) => previous,
  }),
);
export const ownSubjectsQuery = defineQueryOptions({
  key: [...keys.almanac, "own"],
  query: () => almanac.ListOwnSubjects(),
});

export const legendQuery = defineQueryOptions({ key: ["app", "legend"], query: () => lsp.ListLegend() });
export const indentationQuery = defineQueryOptions((path: string) => ({
  key: [...keys.file(path), "indentation"],
  query: () => lsp.DescribeIndentation(path),
}));
// The outline shares the Visual view's key, so it is read again each time the editor sends Go the text.
export const outlineQuery = defineQueryOptions((path: string) => ({
  key: [...keys.draw(path), "outline"],
  query: () => lsp.ListSymbols(path),
}));
export const symbolsQuery = defineQueryOptions(({ query, localization }: { query: string; localization: boolean }) => ({
  key: [...keys.lsp, "symbols", query, localization],
  query: () => lsp.FindSymbols(query, localization, 50),
}));
export const textColorsQuery = defineQueryOptions(
  ({ path, format, text, line }: { path: string; format: Format; text: string; line: number }) => ({
    key: [...keys.lsp, "colors", path, format, text, line],
    query: () => lsp.ColorText(path, format, text, line),
  }),
);

export const fileSearchQuery = defineQueryOptions(({ query, limit }: { query: string; limit: number }) => ({
  key: [...keys.search, "files", query, limit],
  query: () => search.SearchFiles(query, limit),
}));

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
export const notesQuery = defineQueryOptions({ key: [...keys.patch, "notes"], query: () => patch.ListPatches() });
export const tiesQuery = defineQueryOptions({ key: [...keys.patch, "ties"], query: () => patch.ListTies() });
export const patchQuery = defineQueryOptions((version: string) => ({
  key: [...keys.patch, "version", version],
  query: () => patch.FindPatch(version),
}));
export const lexiconQuery = defineQueryOptions(
  ({ kind, start = "", end = "" }: { kind: string; start?: string; end?: string }) => ({
    key: [...keys.lsp, "lexicon", kind, start, end],
    query: () => lsp.BuildLexicon(kind, start, end),
  }),
);
export const lexiconKeyQuery = defineQueryOptions(({ kind, name }: { kind: string; name: string }) => ({
  key: [...keys.lsp, "lexicon-key", kind, name],
  query: () => lsp.DescribeKey(kind, name),
}));
export const classesQuery = defineQueryOptions({ key: [...keys.lsp, "classes"], query: () => lsp.ListClasses() });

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
export const commitFilesQuery = defineQueryOptions(({ dir, hash }: { dir: string; hash: string }) => ({
  key: [...keys.git(dir), "commit", hash],
  query: () => git.ListCommitFiles(dir, hash),
}));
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

export const shellsQuery = defineQueryOptions({ key: keys.shells, query: () => terminal.ListShells() });
export const programsQuery = defineQueryOptions({
  key: ["terminal", "programs"],
  query: () => terminal.ListPrograms(),
});
export const environmentQuery = defineQueryOptions({
  key: ["terminal", "environment"],
  query: () => terminal.ListEnvironment(),
});

// The access is the tools server's address and token.
export const agentsQuery = defineQueryOptions({ key: [...keys.agents, "list"], query: () => agent.ListAgents() });
export const agentFilesQuery = defineQueryOptions({ key: keys.agentFiles, query: () => agent.ListFiles() });
export const nodeQuery = defineQueryOptions({ key: [...keys.agents, "node"], query: () => agent.DescribeNode() });
export const tasksQuery = defineQueryOptions({ key: ["mcp", "tasks"], query: () => mcp.ListTasks() });
export const toolsQuery = defineQueryOptions({ key: ["mcp", "tools"], query: () => mcp.ListTools() });
export const accessQuery = defineQueryOptions({ key: ["mcp", "access"], query: () => mcp.ResolveAccess() });

// A listing's key is "" for the mod's own listing.
export const listingsQuery = defineQueryOptions((modId: string) => ({
  key: [...keys.release(modId), "listings"],
  query: () => steam.ListListings(modId),
}));
export const listingQuery = defineQueryOptions(({ modId, key }: { modId: string; key: string }) => ({
  key: [...keys.release(modId), "listing", key],
  query: () => steam.ReadListing(modId, key),
}));
export const ownListingsQuery = defineQueryOptions((modIds: string[]) => ({
  key: [...keys.ownListings, modIds],
  query: () => Promise.all(modIds.map((modId) => steam.ReadListing(modId, ""))),
}));
export const uploadQuery = defineQueryOptions(({ modId, key }: { modId: string; key: string }) => ({
  key: [...keys.release(modId), "upload", key],
  query: () => steam.ListUpload(modId, key),
}));
export const ignoreQuery = defineQueryOptions((modId: string) => ({
  key: [...keys.release(modId), "ignore"],
  query: () => steam.ReadIgnore(modId),
}));
export const comparisonQuery = defineQueryOptions(({ modId, key }: { modId: string; key: string }) => ({
  key: [...keys.release(modId), "comparison", key],
  query: () => steam.CompareUpload(modId, key),
}));
/** useComparison returns a mutation that asks Steam again about a listing's item. */
export function useComparison() {
  const cache = useQueryCache();
  return useMutation({
    mutation: ({ modId, key }: { modId: string; key: string }) => steam.FetchItem(modId, key),
    onSuccess: (comparison, variables) => cache.setQueryData(comparisonQuery(variables).key, comparison),
  });
}
export const comparedFileQuery = defineQueryOptions(
  ({ modId, key, rel }: { modId: string; key: string; rel: string }) => ({
    key: [...keys.release(modId), "file", key, rel],
    query: () => steam.CompareFile(modId, key, rel),
  }),
);
export const changeNotesQuery = defineQueryOptions(({ modId, key }: { modId: string; key: string }) => ({
  key: [...keys.release(modId), "change-notes", key],
  query: () => steam.ListChangeNotes(modId, key),
}));
export const dlcQuery = defineQueryOptions({ key: [...keys.releases, "dlc"], query: () => steam.ListDLC() });
export const tagsQuery = defineQueryOptions({ key: [...keys.releases, "tags"], query: () => steam.ListTags() });
export const rulesQuery = defineQueryOptions({ key: [...keys.releases, "rules"], query: () => steam.ListRules() });
export const steamStatusQuery = defineQueryOptions({
  key: [...keys.releases, "steam"],
  query: () => steam.DescribeSteam(),
});
export const htmlQuery = defineQueryOptions((bbcode: string) => ({
  key: [...keys.releases, "html", bbcode],
  query: () => steam.ToHTML(bbcode),
}));
export const bbcodeQuery = defineQueryOptions((html: string) => ({
  key: [...keys.releases, "bbcode", html],
  query: () => steam.ToBBCode(html),
}));
