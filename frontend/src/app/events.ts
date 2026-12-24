import type { EntryKey, QueryCache } from "@pinia/colada";
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";

import { TYPING_REST } from "@/lib/match";
import { APP_QUERY_KEYS } from "@/queries/app";
import { EDITOR_QUERY_KEYS } from "@/queries/editor";
import { GIT_QUERY_KEYS } from "@/queries/git";
import { refreshFileHits, SEARCH_QUERY_KEYS } from "@/queries/search";
import { TERMINAL_QUERY_KEYS } from "@/queries/terminal";
import { WIKI_QUERY_KEYS } from "@/queries/wiki";
import { WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import {
  AppAppWindowsChanged,
  AppConfigChanged,
  AppJobChanged,
  AppLayoutChanged,
  GitChanged,
  TerminalShellsChanged,
  WikiChanged,
  WorkspaceFilesChanged,
  WorkspaceOpenWorkspaceChanged,
  WorkspaceTextChanged,
} from "@events";
import { ConfigSection } from "@services/app";
import type { FilesChange } from "@services/workspace";

/** An app event of Go's, with the starts of the keys whose answers it makes stale. */
interface AppEvent {
  name: string;
  stale: EntryKey[];
  /** The part of the config it makes them stale for, which Go sends: one, or every part for "". */
  section?: ConfigSection;
  /** Whether it makes them stale only where it tells of a change on disk. */
  isOnDisk?: boolean;
  /** Whether it makes them stale once it has stopped coming for as long as typing rests. */
  isQuiet?: boolean;
}

/**
 * The app events that make an answer stale. No mutation names a key: the app event its method
 * sends does, here.
 */
const APP_EVENTS: AppEvent[] = [
  // A setting changes what Go answers of the code and its findings.
  {
    name: AppConfigChanged,
    section: ConfigSection.SectionSettings,
    stale: [APP_QUERY_KEYS.settings(), EDITOR_QUERY_KEYS.findings(), EDITOR_QUERY_KEYS.code()],
  },
  {
    name: AppConfigChanged,
    section: ConfigSection.SectionInstalls,
    stale: [WORKSPACE_QUERY_KEYS.root],
  },
  {
    name: AppConfigChanged,
    section: ConfigSection.SectionWorkspaces,
    stale: [
      WORKSPACE_QUERY_KEYS.root,
      APP_QUERY_KEYS.settings(),
      EDITOR_QUERY_KEYS.findings(),
      EDITOR_QUERY_KEYS.code(),
    ],
  },
  { name: AppJobChanged, stale: [APP_QUERY_KEYS.jobs()] },
  { name: AppAppWindowsChanged, stale: [APP_QUERY_KEYS.appWindows()] },
  { name: AppLayoutChanged, stale: [APP_QUERY_KEYS.layouts(), APP_QUERY_KEYS.appWindows()] },
  {
    name: WorkspaceOpenWorkspaceChanged,
    stale: [
      APP_QUERY_KEYS.settings(),
      WORKSPACE_QUERY_KEYS.root,
      EDITOR_QUERY_KEYS.root,
      SEARCH_QUERY_KEYS.root,
      GIT_QUERY_KEYS.root,
      WIKI_QUERY_KEYS.root,
    ],
  },
  // Typing changes no file on disk, and comes many times a second.
  { name: WorkspaceFilesChanged, stale: [WORKSPACE_QUERY_KEYS.unsavedTexts()] },
  // The findings are asked for again once the typing rests, and so is what an editor shows of a
  // text that another file's text decides, as a localization key's text.
  {
    name: WorkspaceFilesChanged,
    stale: [EDITOR_QUERY_KEYS.findings(), EDITOR_QUERY_KEYS.code(), GIT_QUERY_KEYS.files()],
    isQuiet: true,
  },
  {
    name: WorkspaceFilesChanged,
    stale: [
      WORKSPACE_QUERY_KEYS.files(),
      EDITOR_QUERY_KEYS.definitions(),
      WIKI_QUERY_KEYS.lexiconCards(),
      SEARCH_QUERY_KEYS.root,
      GIT_QUERY_KEYS.status(),
    ],
    isOnDisk: true,
  },
  { name: GitChanged, stale: [GIT_QUERY_KEYS.root] },
  { name: TerminalShellsChanged, stale: [TERMINAL_QUERY_KEYS.root] },
  { name: WikiChanged, stale: [WIKI_QUERY_KEYS.root] },
];

/**
 * Makes stale what each app event names, from now on: what is on screen is asked again at once,
 * and the rest when it is next shown. Returns what stops it.
 */
export function listenToAppEvents(queryCache: QueryCache) {
  const stops = APP_EVENTS.map((appEvent) => {
    const makeStale = useDebounceFn(
      () => appEvent.stale.forEach((key) => void queryCache.invalidateQueries({ key })),
      appEvent.isQuiet ? TYPING_REST : 0,
    );

    return Events.On(appEvent.name, (sent) => {
      if (isFitting(appEvent, sent.data)) {
        void makeStale();
      }
    });
  });

  // A text that changed is searched again by itself, where a change on disk asks the whole search
  // again.
  const changedPaths = new Set<string>();
  const searchChanged = useDebounceFn(() => {
    changedPaths.forEach((path) => refreshFileHits(queryCache, path));
    changedPaths.clear();
  }, TYPING_REST);

  stops.push(
    Events.On(WorkspaceTextChanged, (sent) => {
      changedPaths.add(sent.data.path);
      void searchChanged();
    }),
  );

  return () => stops.forEach((stop) => stop());
}

// The rows of one event name share its data's type, which the table cannot say, so each field
// that reads it says which type it is.
function isFitting(appEvent: AppEvent, data: unknown) {
  if (appEvent.section !== undefined) {
    return data === appEvent.section || data === ConfigSection.$zero;
  }

  return !appEvent.isOnDisk || (data as FilesChange).isOnDisk;
}
