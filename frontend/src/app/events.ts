import type { EntryKey, QueryCache } from "@pinia/colada";
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";

import { APP_QUERY_KEYS } from "@/queries/app";
import { EDITOR_QUERY_KEYS } from "@/queries/editor";
import { refreshFileHits, SEARCH_QUERY_KEYS } from "@/queries/search";
import { WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import {
  AppAppWindowsChanged,
  AppConfigChanged,
  AppJobChanged,
  AppLayoutChanged,
  WorkspaceFilesChanged,
  WorkspaceOpenWorkspaceChanged,
  WorkspaceTextChanged,
} from "@events";

/** An app event of Go's, with the starts of the keys whose answers it makes stale. */
interface AppEvent {
  name: string;
  stale: EntryKey[];
  /** Whether it makes them stale only where it tells of a change on disk. */
  isOnDisk?: boolean;
  /** How long it must have stopped coming before it makes them stale, in milliseconds. */
  quietFor?: number;
}

/**
 * The app events that make an answer stale. No mutation names a key: the app event its method
 * sends does, here.
 */
const APP_EVENTS: AppEvent[] = [
  {
    name: AppConfigChanged,
    stale: [
      APP_QUERY_KEYS.settings(),
      WORKSPACE_QUERY_KEYS.root,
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
    ],
  },
  // Typing changes no file on disk, and comes many times a second.
  { name: WorkspaceFilesChanged, stale: [WORKSPACE_QUERY_KEYS.unsavedTexts()] },
  // The findings are asked for again once the typing rests, and so is what an editor shows of a
  // text that another file's text decides, as a localization key's text.
  {
    name: WorkspaceFilesChanged,
    stale: [EDITOR_QUERY_KEYS.findings(), EDITOR_QUERY_KEYS.code()],
    quietFor: 300,
  },
  {
    name: WorkspaceFilesChanged,
    stale: [WORKSPACE_QUERY_KEYS.files(), EDITOR_QUERY_KEYS.definitions(), SEARCH_QUERY_KEYS.root],
    isOnDisk: true,
  },
];

/** How long typing must have rested before a text search looks through the typed text again. */
const TYPING_REST = 300;

/**
 * Makes stale what each app event names, from now on: what is on screen is asked again at once,
 * and the rest when it is next shown. Returns what stops it.
 */
export function listenToAppEvents(queryCache: QueryCache) {
  const stops = APP_EVENTS.map((appEvent) => {
    const makeStale = useDebounceFn(() => {
      for (const key of appEvent.stale) {
        void queryCache.invalidateQueries({ key });
      }
    }, appEvent.quietFor ?? 0);

    return Events.On(appEvent.name, (sent: { data?: { isOnDisk?: boolean } }) => {
      if (!appEvent.isOnDisk || sent.data?.isOnDisk) {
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
