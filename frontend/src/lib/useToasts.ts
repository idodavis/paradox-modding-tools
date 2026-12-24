import { useToast } from "@nuxt/ui/composables";
import type { Toast } from "@nuxt/ui/composables";
import { Call, Clipboard } from "@wailsio/runtime";

import { formatError } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { Service } from "@services/app";

/** What PMT says to the user outside the page they are on: a toast of Nuxt UI's. */
interface ToastOptions extends Partial<Toast> {
  /** Names the toast, which then also offers "Not again" and is not shown once that was taken. */
  onceId?: string;
}

const NOT_AGAIN = "toastsNotAgain";

/** How long a refusal stays, in milliseconds. */
const REFUSAL_DURATION = 10_000;

/** The icon a toast leads with, by its color, unless it is given another. */
const TOAST_ICONS: Record<string, string> = {
  neutral: "i-lucide-info",
  success: "i-lucide-circle-check",
  warning: "i-lucide-triangle-alert",
  error: "i-lucide-circle-x",
};

/** Returns the ways PMT says something to the user: any toast, an error, and "(what) copied". */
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

  /**
   * Says an error, once however many parts tell of it, and writes it to PMT's log. What Go would
   * not do goes by itself; a failure of the frontend's own stays until it is closed.
   * @param title What was asked for, and "" where the error alone says it.
   */
  function showError(title: string, error: unknown) {
    const text = formatError(error);
    const isRefusal = !(error instanceof Error) || error instanceof Call.RuntimeError;
    const heading = title || (isRefusal ? text : "Something in PMT failed");

    showToast({
      id: text,
      title: heading,
      description: heading === text ? "" : text,
      color: isRefusal ? "warning" : "error",
      duration: isRefusal ? REFUSAL_DURATION : 0,
      actions: isRefusal
        ? []
        : [{ label: "Copy the bug report", onClick: () => void copyBugReport() }],
    });
    void Service.WriteLog(`${heading}: ${error instanceof Error ? error.stack : text}`);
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

  async function copyBugReport() {
    const { text } = await Service.DescribeBugReport();

    await copyText("The bug report", text, "Paste it into a new issue on PMT's GitHub.");
  }

  return { showToast, showError, copyText, copyBugReport };
}
