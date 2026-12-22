import { defineMutation, defineQueryOptions } from "@pinia/colada";
import type { GitStatus } from "@pierre/trees";

import { formatNumber } from "@/lib/format";
import { Act, Service } from "@services/git";
import type { ActRequest, Repository } from "@services/git";

/** The git refs of a repository whose name fits what was typed, and all of them for "". */
interface AskedGitRefs {
  folder: string;
  typed: string;
}

/** The newest commits of a repository, a limit of them at most. */
interface AskedCommits {
  folder: string;
  limit: number;
}

/** One commit of a repository. */
interface AskedCommit {
  folder: string;
  hash: string;
}

/** A file as git has it at a revision, as Go's ReadFile takes one. */
interface AskedRevision {
  path: string;
  revision: string;
}

export const GIT_QUERY_KEYS = {
  root: ["git"] as const,
  status: () => [...GIT_QUERY_KEYS.root, "status"] as const,
  output: () => [...GIT_QUERY_KEYS.root, "output"] as const,
  gitRefs: (asked: AskedGitRefs) => [...GIT_QUERY_KEYS.root, "git-refs", asked] as const,
  commits: (asked: AskedCommits) => [...GIT_QUERY_KEYS.root, "commits", asked] as const,
  commitFiles: (asked: AskedCommit) => [...GIT_QUERY_KEYS.root, "commit-files", asked] as const,
  files: () => [...GIT_QUERY_KEYS.root, "files"] as const,
  file: (asked: AskedRevision) => [...GIT_QUERY_KEYS.files(), "text", asked] as const,
  changedLines: (path: string) => [...GIT_QUERY_KEYS.files(), "changed-lines", path] as const,
};

/**
 * What one of the letters Go gives for a file's change says: its words, the color they are drawn
 * in, the file tree's own name for it, and the letter drawn where that is another.
 */
interface GitLetter {
  label: string;
  textClass: string;
  treeStatus: GitStatus;
  letter?: string;
}

/** git's letters for a file, as Go gives them: "?" for one git does not track, U for a conflict. */
export const GIT_LETTERS: Record<string, GitLetter> = {
  M: { label: "Modified", textClass: "text-warning", treeStatus: "modified" },
  T: { label: "Modified", textClass: "text-warning", treeStatus: "modified", letter: "M" },
  A: { label: "Added", textClass: "text-success", treeStatus: "added" },
  C: { label: "Copied", textClass: "text-info", treeStatus: "added" },
  D: { label: "Deleted", textClass: "text-error", treeStatus: "deleted" },
  R: { label: "Renamed", textClass: "text-info", treeStatus: "renamed" },
  "?": { label: "Untracked", textClass: "text-success", treeStatus: "untracked", letter: "U" },
  U: { label: "Merge conflict", textClass: "text-error", treeStatus: "modified", letter: "!" },
};

/** An act that brings a repository in step with its remotes. */
interface SyncAct {
  act: Act;
  label: string;
  iconName: string;
  /** Whether it needs the branch to follow a remote's. */
  needsUpstream: boolean;
}

/** The acts that bring a repository in step with its remotes, as each of its menus offers them. */
export const SYNC_ACTS: SyncAct[] = [
  { act: Act.ActFetch, label: "Fetch", iconName: "i-lucide-cloud-download", needsUpstream: false },
  { act: Act.ActPull, label: "Pull", iconName: "i-lucide-arrow-down-to-line", needsUpstream: true },
  { act: Act.ActPush, label: "Push", iconName: "i-lucide-arrow-up-from-line", needsUpstream: true },
];

/** Returns what a repository has checked out: its branch, or the short hash of its commit. */
export function nameGitHead(repository: Repository) {
  return repository.branch || repository.headHash;
}

/** Returns how far a branch is from the remote branch it follows, as "3 up, 1 down". */
export function describeDistance({ ahead, behind }: { ahead: number; behind: number }) {
  return `${formatNumber(ahead)} up, ${formatNumber(behind)} down`;
}

/** What git says of the open workspace's own folders: its repositories, and the folders in none. */
export const gitStatusQuery = defineQueryOptions({
  key: GIT_QUERY_KEYS.status(),
  query: async () => {
    const status = await Service.ReadStatus();

    return {
      ...status,
      repositories: status.repositories ?? [],
      otherFolders: status.otherFolders ?? [],
    };
  },
});

/** The newest lines git wrote while acts ran, the oldest first. */
export const gitOutputQuery = defineQueryOptions({
  key: GIT_QUERY_KEYS.output(),
  query: async () => (await Service.ListOutput()) ?? [],
});

/** The branches, the remotes' branches and the git tags of a repository, the best fit first. */
export const gitRefsQuery = defineQueryOptions((asked: AskedGitRefs) => ({
  key: GIT_QUERY_KEYS.gitRefs(asked),
  query: async () => (await Service.ListRefs(asked.folder, asked.typed)) ?? [],
}));

/** The newest commits of a repository's branch and its upstream, each with its lanes. */
export const commitsQuery = defineQueryOptions((asked: AskedCommits) => ({
  key: GIT_QUERY_KEYS.commits(asked),
  query: async () => (await Service.ListCommits(asked.folder, asked.limit)) ?? [],
}));

/** The files a commit changed. */
export const commitFilesQuery = defineQueryOptions((asked: AskedCommit) => ({
  key: GIT_QUERY_KEYS.commitFiles(asked),
  query: async () => (await Service.ListCommitFiles(asked.folder, asked.hash)) ?? [],
}));

/** A file's text as git has it at a revision, which is empty where the revision has no such file. */
export const gitFileQuery = defineQueryOptions((asked: AskedRevision) => ({
  key: GIT_QUERY_KEYS.file(asked),
  query: () => Service.ReadFile(asked.path, asked.revision),
}));

/** What a file's text, as an editor has it, differs by from the last commit's. */
export const changedLinesQuery = defineQueryOptions((path: string) => ({
  key: GIT_QUERY_KEYS.changedLines(path),
  query: async () => (await Service.ListChangedLines(path)) ?? [],
}));

/**
 * Runs an act of source control in a repository. Gives the question to ask first where the act
 * loses work, and null once it has run.
 */
export const useRunGitAct = defineMutation({
  mutation: (request: ActRequest) => Service.RunAct(request),
});
