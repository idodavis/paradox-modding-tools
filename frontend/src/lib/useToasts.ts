import { useToast } from "@nuxt/ui/composables";
import { Clipboard } from "@wailsio/runtime";

import { formatError } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { Service } from "@services/app";

/** What a toast offers: a button's words, and what it runs. */
interface ToastOffer {
  label: string;
  run: () => unknown;
}

/** What PMT says to the user outside the page they are on. */
interface ToastOptions {
  title: string;
  description?: string;
  color?: "neutral" | "success" | "warning" | "error";
  /** Whether it stays until the user closes it, where it goes by itself after a few seconds. */
  stays?: boolean;
  offers?: ToastOffer[];
  /** Names the toast, which then also offers "Not again" and is not shown once that was taken. */
  onceId?: string;
}

const NOT_AGAIN = "toastsNotAgain";

/** Returns the ways PMT says something to the user: any toast, a failure, and "(what) copied". */
export function useToasts() {
  const toast = useToast();

  function showToast(options: ToastOptions) {
    const notAgain = readKept<string[]>("app", NOT_AGAIN, []);
    const { onceId } = options;
    if (onceId !== undefined && notAgain.includes(onceId)) {
      return;
    }

    const offers = [...(options.offers ?? [])];
    if (onceId !== undefined) {
      offers.push({
        label: "Not again",
        run: () => writeKept("app", NOT_AGAIN, [...notAgain, onceId]),
      });
    }

    toast.add({
      title: options.title,
      description: options.description,
      color: options.color ?? "neutral",
      duration: options.stays ? 0 : 5000,
      actions: offers.map((offer) => ({ label: offer.label, onClick: () => void offer.run() })),
    });
  }

  /** Says a failure once, and writes it to PMT's log. */
  function showError(title: string, error: unknown) {
    const description = formatError(error);

    showToast({ title, description, color: "error", stays: true });
    void Service.WriteLog(`${title}: ${description}`);
  }

  /**
   * Copies a text, and says so.
   * @param what What was copied, as "Diagnostics".
   */
  async function copyText(what: string, text: string) {
    await Clipboard.SetText(text);
    showToast({ title: `${what} copied`, color: "success" });
  }

  return { showToast, showError, copyText };
}
