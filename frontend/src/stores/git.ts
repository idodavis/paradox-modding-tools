/** The git store: whether git is installed, the workspace's repositories, and what the session keeps about them. */
import { defineStore } from "pinia";
import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { Events } from "@wailsio/runtime";
import { computed, reactive, shallowRef } from "vue";

import * as gitApi from "@services/git/service";
import type { Place } from "@services/workspace/models";
import { gitInstalledQuery, keys, repositoriesQuery, rootsQuery } from "../queries";

/** OUTPUT_LINES is how many lines of git's output the store keeps. */
const OUTPUT_LINES = 300;
/** STAGE is the git command that stages the files whose paths follow it. */
export const STAGE = ["add", "--"] as const;
/** UNSTAGE is the git command that unstages the files whose paths follow it. */
export const UNSTAGE = ["reset", "-q", "--"] as const;

export const useGitStore = defineStore("git", () => {
  const cache = useQueryCache();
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
  /**
   * The words for the git command that takes long and runs now, such as
   * "Pushing", or "" while none runs.
   */
  const activity = shallowRef("");
  Events.On("git:running", ({ data }) => (activity.value = data));

  /** The agent folder's and the user's own mods' roots in no repository: only they may be given one. */
  const bare = computed(() =>
    (roots.value ?? []).filter(
      (root) =>
        !root.readOnly && !repositories.value.some((repo) => repo.origins?.includes(root.origin)),
    ),
  );

  /** findRoot returns the root of the repository that holds a file's folder, or "". */
  const findRoot = (place: Pick<Place, "origin"> | null | undefined): string =>
    repositories.value.find((repository) => repository.origins?.includes(place?.origin ?? ""))
      ?.root ?? "";

  /** output returns the lines git printed, newest last, from git:output. */
  const output = (): readonly string[] => lines.value;

  /** initialize starts a repository in the given folder and reads the git queries again. */
  const { mutate: initialize } = useMutation({
    mutation: (dir: string) => gitApi.Run(dir, "init"),
    onSuccess: () => cache.invalidateQueries({ key: keys.gits }),
  });

  return {
    isInstalled,
    repositories,
    bare,
    graphRoot,
    folded,
    commitTarget,
    activity,
    findRoot,
    output,
    initialize,
  };
});
