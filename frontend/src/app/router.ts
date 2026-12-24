import { Events } from "@wailsio/runtime";
import { createRouter, createWebHashHistory } from "vue-router";

import { findPage, PAGES } from "@/app/pages";
import { APP_WINDOW_NAME, holdsPage } from "@/app/windows";
import { readKept, writeKept } from "@/lib/kept";
import { readQuery } from "@/lib/query";
import { appWindowsQuery } from "@/queries/app";
import { openWorkspaceQuery } from "@/queries/workspace";
import { AppAddressShown } from "@events";
import { Service as AppService } from "@services/app";
import { Service as McpService } from "@services/mcp";

/** The name of the route of an address that no page has, which shows no page. */
export const NO_PAGE = "none";

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    ...PAGES.map((page) => ({
      name: page.name,
      path: `/${page.name}`,
      component: page.component,
      props: (route: { query: Record<string, unknown> }) =>
        Object.fromEntries(page.holds.map((held) => [held, route.query[held]])),
    })),
    { name: NO_PAGE, path: "/:address(.*)*", component: { render: () => null } },
  ],
});

function nameKept(page: string) {
  return `address.${page}`;
}

/**
 * Returns the address a page was last shown on in a workspace, so that its tab goes back there,
 * and the page's own address where it was never shown.
 */
export function findLastAddress(page: string, workspaceId: string) {
  return readKept({ workspace: workspaceId }, nameKept(page), `/${page}`);
}

/** Returns whether this app window holds a page, as the main window and a page's own do. */
async function isPageHolder() {
  const appWindows = (await readQuery(appWindowsQuery)) ?? [];

  return holdsPage(appWindows.find((appWindow) => appWindow.name === APP_WINDOW_NAME));
}

// A page shows in one app window: its own where it has one, and else the main window. An address
// of a page that another app window shows is handed to Go, which tells that one. An app window
// that holds no page, as one of editors, shows the address it opened on. Where an address has no
// page, or its page needs a workspace and none is open, the first page shows, which needs none.
router.beforeEach(async (to) => {
  const page = findPage(to.name);
  if (page === undefined) {
    return to.name === NO_PAGE ? { name: PAGES[0].name } : true;
  }

  const holderName = await AppService.FindPageHolder(page.name);
  if (holderName !== APP_WINDOW_NAME && (await isPageHolder())) {
    await AppService.ShowAddress(holderName, to.fullPath);

    return false;
  }

  if (page.needsWorkspace && !(await readQuery(openWorkspaceQuery))) {
    return { name: PAGES[0].name };
  }

  return true;
});

// Go is told what the user looks at, for the agents, and the address is kept for the page's tab.
// An app window that holds no page keeps none: its address, as Code's with no explorer, would be
// the tab's, and the main window would then show Code with nothing in it.
router.afterEach(async (to) => {
  void McpService.SetView({
    appWindow: APP_WINDOW_NAME,
    address: to.fullPath,
    chip: { label: "", path: "", startLine: 0, endLine: 0, text: "" },
  });

  const openWorkspace = await readQuery(openWorkspaceQuery);
  if (
    openWorkspace &&
    typeof to.name === "string" &&
    to.name !== NO_PAGE &&
    (await isPageHolder())
  ) {
    writeKept({ workspace: openWorkspace.id }, nameKept(to.name), to.fullPath);
  }
});

Events.On(AppAddressShown, (event) => {
  if (event.data.appWindow === APP_WINDOW_NAME) {
    void router.push(event.data.address);
  }
});
