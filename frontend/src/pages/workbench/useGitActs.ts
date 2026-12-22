import { askConfirm } from "@/lib/dialog";
import { useRunGitAct } from "@/queries/git";
import type { Act, ActRequest } from "@services/git";

/** Returns what runs an act of source control, and whether one is running anywhere. */
export function useGitActs() {
  const { mutateAsync: run, isLoading: isRunning } = useRunGitAct();

  async function runRequest(request: ActRequest): Promise<boolean> {
    // git's refusal is the mutation's to say
    const question = await run(request).catch(() => undefined);
    if (question == null) {
      return question === null;
    }

    const { act, title, description, confirmLabel } = question;
    const isConfirmed = await askConfirm({ title, description, confirmLabel, isDestructive: true });

    return isConfirmed === true && runRequest({ ...request, act, isConfirmed: true });
  }

  /**
   * Runs an act in a repository, on what the act is about. An act that loses work asks first.
   * Returns whether it ran.
   */
  function runAct(act: Act, folder: string, on: Partial<ActRequest> = {}) {
    return runRequest({
      paths: null,
      name: "",
      target: "",
      commitMessage: "",
      isConfirmed: false,
      ...on,
      act,
      folder,
    });
  }

  return { runAct, isRunning };
}
