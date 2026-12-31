import {
  createRouter,
  createWebHashHistory,
  type RouteLocationNormalized,
  type RouteRecordRaw,
  type Router,
} from "vue-router";

import { loadQuery } from "@/lib/query";
import { saveUnsaved } from "@/pages/code/editor/models";
import { layoutQuery } from "@/queries/app";
import { stateQuery } from "@/queries/workspace";
import { useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";

import { isWorkspacePage, PAGES, type PageName } from "./pages";
import { IS_MAIN_WINDOW, THIS_ROW, THIS_WINDOW } from "./windows";

/** Sends a route to the app window that has its page, and opens the workspace of the route. */
export const router: Router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: "/", redirect: { name: "library" } },
    ...(Object.keys(PAGES) as PageName[]).map(makeRoute),
  ],
});

router.beforeEach(async (target, previous) => {
  const windows = useWindowsStore();
  const workspace = useWorkspaceStore();
  const id = "id" in target.params ? target.params.id : "";

  await loadQuery(layoutQuery).catch(() => undefined);

  // An app window that Go opens is given its name alone.
  if (THIS_ROW && !previous.name && !id)
    return router.resolve({ name: THIS_ROW.page, params: { id: workspace.activeId() } }).fullPath;

  // A page shows in the app window that has it, but one with a part of Code is on Code's route too.
  const holder = windows.findHolder(String(target.name));
  const isOwn = target.name === (previous.name ?? THIS_ROW?.page) && id === workspace.activeId();
  const isHere = holder === THIS_WINDOW || (!IS_MAIN_WINDOW && isOwn);
  // The main one opens the workspace itself, since a switch may close this one.
  if (!isHere && !IS_MAIN_WINDOW) {
    windows.ask(holder, { type: "page", path: target.fullPath });

    return false;
  }

  if (!id) return;
  // One that is popped out comes back while the workspace opens.
  const isOpening = !IS_MAIN_WINDOW && windows.layout?.workspaceId === id;
  if (id === workspace.activeId() && isOpening) return;

  // Go's state waits for a scan under way, and says whether the workspace is open already.
  await loadQuery(stateQuery).catch(() => undefined);
  const isSwitch = id !== workspace.activeId();
  if (isSwitch && !(await saveUnsaved("Switching workspace"))) return false;
  const opens = isSwitch || !workspace.isOpen();
  if (opens) workspace.open(id);
  if (isHere) return;

  // The other one's address follows the workspace by itself.
  if (opens) windows.showWindow(holder);
  else windows.ask(holder, { type: "page", path: target.fullPath });

  return false;
});

/** Returns the route of a page, whose path ends with its name. */
function makeRoute(name: PageName): RouteRecordRaw {
  return {
    name,
    path: isWorkspacePage(name) ? `/workspace/:id/${name}` : `/${name}`,
    component: PAGES[name].component,
    props: resolveProps,
  };
}

/** Returns the props a page takes: the workspace's id and whatever the query names. */
function resolveProps(route: RouteLocationNormalized): Record<string, unknown> {
  return { ...route.params, ...route.query };
}
