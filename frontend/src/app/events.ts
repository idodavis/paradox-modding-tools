import type { EntryKey, QueryCache } from "@pinia/colada";
import { Events } from "@wailsio/runtime";

import { APP_QUERY_KEYS } from "@/queries/app";
import { WORKSPACE_QUERY_KEYS } from "@/queries/workspace";
import {
  AppAppWindowsChanged,
  AppConfigChanged,
  AppJobChanged,
  WorkspaceOpenWorkspaceChanged,
} from "@events";

/** An app event of Go's, with the starts of the keys whose answers it makes stale. */
interface AppEvent {
  name: string;
  stale: EntryKey[];
}

/**
 * The app events that make an answer stale. No mutation names a key: the app event its method
 * sends does, here.
 */
const APP_EVENTS: AppEvent[] = [
  {
    name: AppConfigChanged,
    stale: [APP_QUERY_KEYS.settings(), WORKSPACE_QUERY_KEYS.root],
  },
  { name: AppJobChanged, stale: [APP_QUERY_KEYS.jobs()] },
  { name: AppAppWindowsChanged, stale: [APP_QUERY_KEYS.appWindows()] },
  {
    name: WorkspaceOpenWorkspaceChanged,
    stale: [APP_QUERY_KEYS.settings(), WORKSPACE_QUERY_KEYS.root],
  },
];

/**
 * Makes stale what each app event names, from now on: what is on screen is asked again at once,
 * and the rest when it is next shown. Returns what stops it.
 */
export function listenToAppEvents(queryCache: QueryCache) {
  const stops = APP_EVENTS.map((appEvent) =>
    Events.On(appEvent.name, () => {
      for (const key of appEvent.stale) {
        void queryCache.invalidateQueries({ key });
      }
    }),
  );

  return () => stops.forEach((stop) => stop());
}
