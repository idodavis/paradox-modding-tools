import { defineStore } from "pinia";
import { useMutation, useQuery } from "@pinia/colada";
import { Events } from "@wailsio/runtime";
import { partition } from "es-toolkit";
import { computed, reactive, shallowRef } from "vue";

import { THIS_WINDOW } from "@/app/windows";
import { confirm } from "@/lib/feedback";
import { listUnsaved, nameFiles } from "@/pages/code/editor/models";
import { gitInstalledQuery, repositoriesQuery } from "@/queries/git";
import { rootsQuery } from "@/queries/workspace";
import { Operation, type Change, type Status } from "@services/git/models";
import * as gitApi from "@services/git/service";
import type { Place } from "@services/workspace/models";

import { useWindowsStore } from "./windows";

/** OUTPUT_LINES is how many commands and texts of git's output the store keeps. */
const OUTPUT_LINES = 300;
/** STAGE is the git command that stages the files whose paths follow it. */
export const STAGE = ["add", "--"] as const;

/** Names what a repository has checked out: a branch, a rebase under way, or a commit on no branch. */
export function nameBranch({ branch, operation }: Status): string {
  return branch || (operation === Operation.OperationRebase ? "Rebasing" : "No branch");
}

export const useGitStore = defineStore("git", () => {
  const windows = useWindowsStore();
  const { data: listed } = useQuery(repositoriesQuery);
  const { data: roots } = useQuery(rootsQuery);
  const { data: installed } = useQuery(gitInstalledQuery);
  /** Whether git is on the PATH. It counts as installed until Go answers, to avoid a flash of its absence. */
  const isInstalled = computed(() => installed.value ?? true);
  /** Each repository of the workspace's own folders: its root and the origins in it. */
  const repositories = computed(() => listed.value ?? []);
  /** The root of the repository picked in the Graph's header, or "" until one is picked. */
  const graphRoot = shallowRef("");
  /** The roots of the repositories whose sections are folded. */
  const folded = reactive(new Set<string>());
  /** The root of the repository whose commit box takes the focus next, or "". */
  const commitTarget = shallowRef("");
  const lines = shallowRef<string[]>([]);

  Events.On("git:output", ({ data }) => {
    lines.value = [...lines.value.slice(1 - OUTPUT_LINES), data];
  });

  /** The roots of the user's own mods and folders in no repository: only they may be given one. */
  const bare = computed(() =>
    (roots.value ?? []).filter(
      ({ origin, readOnly, missing }) =>
        !readOnly && !missing && !repositories.value.some((repo) => repo.origins?.includes(origin)),
    ),
  );

  /** findRoot returns the root of the repository that holds a file's folder, or "". */
  const findRoot = (place: Pick<Place, "origin"> | null | undefined): string =>
    repositories.value.find((repository) => repository.origins?.includes(place?.origin ?? ""))
      ?.root ?? "";

  /** output returns the user's git commands and what each printed, newest last. */
  const output = (): readonly string[] => lines.value;

  /** Unstages files, a renamed one under both its names. */
  async function unstage(root: string, files: Change[]): Promise<void> {
    const paths = files.flatMap(({ from, path }) => (from ? [from, path] : [path]));
    await gitApi.Run(root, "reset", "-q", "--", ...paths);
  }

  /** Asks, then discards the unstaged changes of files, and their unsaved text in every app window. */
  async function discard(root: string, files: Change[]): Promise<void> {
    const unsaved = (await listUnsaved()).filter(({ foldedPath }) =>
      files.some(({ place }) => place.foldedPath === foldedPath),
    );
    const confirmed = await confirm.open({
      title: "Discard the changes?",
      body: describeDiscard(files, unsaved),
      confirm: "Discard",
      destructive: true,
    });
    if (!confirmed) return;
    await gitApi.Discard(
      root,
      files.map(({ path }) => path),
    );
    for (const place of unsaved) {
      const holder = windows.holderOf(place.foldedPath) || THIS_WINDOW;
      windows.ask(holder, { type: "discarded", place }, false);
    }
  }

  /** Starts a repository in the given folder. */
  const { mutate: initialize } = useMutation({
    mutation: (dir: string) => gitApi.Run(dir, "init"),
  });

  return {
    isInstalled,
    repositories,
    bare,
    graphRoot,
    folded,
    commitTarget,
    findRoot,
    output,
    unstage,
    discard,
    initialize,
  };
});

/** Says what a discard does to files, and which of them lose unsaved text. */
function describeDiscard(files: Change[], unsaved: Place[]): string {
  const [untracked, tracked] = partition(files, ({ status }) => status === "untracked");
  const name = (changes: Change[]) => nameFiles(changes.map(({ path }) => path));
  const acts = [
    tracked.length && `drops the unstaged changes to ${name(tracked)}`,
    untracked.length && `deletes the untracked ${name(untracked)}`,
  ].filter(Boolean);
  const lost = nameFiles(unsaved.map(({ relativePath }) => relativePath));

  return `This ${acts.join(" and ")}.${lost && ` The unsaved text of ${lost} goes too.`}`;
}
