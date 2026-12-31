import { defineQueryOptions } from "@pinia/colada";

import { loadQuery, UNWATCHED_STALE_TIME } from "@/lib/query";
import * as git from "@services/git/service";

export const GIT_QUERY_KEYS = {
  root: ["git"] as const,
  installed: () => [...GIT_QUERY_KEYS.root, "installed"] as const,
  /** Covers every key below, all of which hang on the open workspace. */
  repositories: () => [...GIT_QUERY_KEYS.root, "repositories"] as const,
  repositoryList: () => [...GIT_QUERY_KEYS.repositories(), "list"] as const,
  statuses: () => [...GIT_QUERY_KEYS.repositories(), "status"] as const,
  status: (dir: string) => [...GIT_QUERY_KEYS.statuses(), dir] as const,
  /** Covers what a repository's history holds: all that is read of it but its status. */
  history: (dir: string) => [...GIT_QUERY_KEYS.repositories(), "history", dir] as const,
  refs: (dir: string) => [...GIT_QUERY_KEYS.history(dir), "refs"] as const,
  remotes: (dir: string) => [...GIT_QUERY_KEYS.history(dir), "remotes"] as const,
  commits: (dir: string, refs: string[], limit: number) =>
    [...GIT_QUERY_KEYS.history(dir), "commits", refs, limit] as const,
  commitFiles: (dir: string, hash: string) =>
    [...GIT_QUERY_KEYS.history(dir), "commit", hash] as const,
  file: (dir: string, revision: string, path: string) =>
    [...GIT_QUERY_KEYS.history(dir), "file", revision, path] as const,
  repositoryWork: () => [...GIT_QUERY_KEYS.repositories(), "work"] as const,
  repositoryWorkOf: (roots: string[]) => [...GIT_QUERY_KEYS.repositoryWork(), roots] as const,
};

export const gitInstalledQuery = defineQueryOptions({
  key: GIT_QUERY_KEYS.installed(),
  query: () => git.IsInstalled(),
});

// PMT does not watch a repository's .git folder, which a git run outside it changes.
export const repositoriesQuery = defineQueryOptions({
  key: GIT_QUERY_KEYS.repositoryList(),
  query: async () => (await git.ListRepositories()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

export const gitStatusQuery = defineQueryOptions((dir: string) => ({
  key: GIT_QUERY_KEYS.status(dir),
  query: () => git.ReadStatus(dir),
  staleTime: UNWATCHED_STALE_TIME,
}));

export const refsQuery = defineQueryOptions((dir: string) => ({
  key: GIT_QUERY_KEYS.refs(dir),
  query: async () => (await git.ListRefs(dir)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

export const remotesQuery = defineQueryOptions((dir: string) => ({
  key: GIT_QUERY_KEYS.remotes(dir),
  query: async () => (await git.ListRemotes(dir)) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
}));

export const commitsQuery = defineQueryOptions(
  ({ dir, refs, limit }: { dir: string; refs: string[]; limit: number }) => ({
    key: GIT_QUERY_KEYS.commits(dir, refs, limit),
    query: async () => (await git.ListCommits(dir, limit, refs)) ?? [],
    staleTime: UNWATCHED_STALE_TIME,
  }),
);

export const commitFilesQuery = defineQueryOptions(
  ({ dir, hash }: { dir: string; hash: string }) => ({
    key: GIT_QUERY_KEYS.commitFiles(dir, hash),
    query: async () => (await git.ListCommitFiles(dir, hash)) ?? [],
  }),
);

export const gitFileQuery = defineQueryOptions(
  ({ dir, revision, path }: { dir: string; revision: string; path: string }) => ({
    key: GIT_QUERY_KEYS.file(dir, revision, path),
    query: () => git.ReadFile(dir, revision, path),
    staleTime: UNWATCHED_STALE_TIME,
  }),
);

/** Reads the status and last commit of each of the given repositories. */
export const repositoryWorkQuery = defineQueryOptions((roots: string[]) => ({
  key: GIT_QUERY_KEYS.repositoryWorkOf(roots),
  query: () =>
    Promise.all(
      roots.map(async (dir) => ({
        status: await loadQuery(gitStatusQuery(dir)),
        commit: (await loadQuery(commitsQuery({ dir, refs: [], limit: 1 })))?.[0],
      })),
    ),
  staleTime: UNWATCHED_STALE_TIME,
}));
