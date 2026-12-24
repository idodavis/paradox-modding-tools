import ui from "@nuxt/ui/vue-plugin";
import { PiniaColada } from "@pinia/colada";
import { createPinia } from "pinia";
import { createApp } from "vue";

import AppShell from "@/app/AppShell.vue";
import { router } from "@/app/router";
import { readQuery } from "@/lib/query";
import { useToasts } from "@/lib/useToasts";
import { settingsQuery } from "@/queries/app";

import "@/styles/main.css";

const app = createApp(AppShell).use(createPinia());
const { showError } = app.runWithContext(useToasts);

// An error anywhere in the frontend is said.
app.config.errorHandler = (error) => showError("", error);
window.addEventListener("unhandledrejection", (event) => {
  const reason: unknown = event.reason;
  // Monaco cancels what it no longer needs, as the hover of an editor that closed.
  if (!(reason instanceof Error && reason.name === "Canceled")) {
    showError("", reason);
  }
});
window.addEventListener("error", (event) => {
  // The browser's notice that a resize observer changed the layout again within one frame is
  // harmless.
  if (!event.message.startsWith("ResizeObserver loop")) {
    showError("", event.error ?? new Error(event.message));
  }
});

// A page whose code cannot be read says so.
router.onError((error) => showError("This page could not be shown", error));

app
  .use(PiniaColada, {
    // An answer is fresh until an app event says otherwise (app/events.ts), so no focus and no
    // return to a page asks again.
    queryOptions: { staleTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false },
    // A change that fails is said once, here, whichever part asked for it.
    mutationOptions: { onError: (error) => showError("", error) },
  })
  .use(router)
  .use(ui);

// The settings are read first, so that the frontend never draws with a setting it does not know.
void app.runWithContext(() => readQuery(settingsQuery(""))).then(() => app.mount("#app"));
