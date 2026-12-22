import { useToast } from "@nuxt/ui/composables";
import type { Toast } from "@nuxt/ui/composables";
import { Clipboard } from "@wailsio/runtime";

import { formatError } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { Service } from "@services/app";

/** What PMT says to the user outside the page they are on: a toast of Nuxt UI's. */
interface ToastOptions extends Partial<Toast> {
  /** Names the toast, which then also offers "Not again" and is not shown once that was taken. */
  onceId?: string;
}

const NOT_AGAIN = "toastsNotAgain";

/** The icon a toast leads with, by its color, unless it is given another. */
const TOAST_ICONS: Record<string, string> = {
  neutral: "i-lucide-info",
  success: "i-lucide-circle-check",
  warning: "i-lucide-triangle-alert",
  error: "i-lucide-circle-x",
};

/** Returns the ways PMT says something to the user: any toast, a failure, and "(what) copied". */
export function useToasts() {
  const toast = useToast();

  function showToast({ onceId, ...given }: ToastOptions) {
    const options = { icon: TOAST_ICONS[given.color ?? "neutral"], ...given };
    if (onceId === undefined) {
      toast.add(options);

      return;
    }

    const notAgain = readKept<string[]>("app", NOT_AGAIN, []);
    if (!notAgain.includes(onceId)) {
      toast.add({
        ...options,
        actions: [
          ...(options.actions ?? []),
          {
            label: "Not again",
            onClick: () => writeKept("app", NOT_AGAIN, [...notAgain, onceId]),
          },
        ],
      });
    }
  }

  /** Says a failure until it is closed, and writes it to PMT's log. */
  function showError(title: string, error: unknown) {
    const description = formatError(error);

    showToast({ title, description, color: "error", duration: 0 });
    void Service.WriteLog(`${title}: ${description}`);
  }

  /**
   * Copies a text, and says so.
   * @param what What was copied, as "The bug report".
   * @param description Where it goes next, where the title alone does not say.
   */
  async function copyText(what: string, text: string, description?: string) {
    await Clipboard.SetText(text);
    showToast({ title: `${what} copied`, description, color: "success" });
  }

  return { showToast, showError, copyText };
}
