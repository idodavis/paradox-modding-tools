import { defineMutation, defineQueryOptions } from "@pinia/colada";

import { Service } from "@services/terminal";
import type { NewShell } from "@services/terminal";

/** A line of a shell's output, as its terminal has the text. */
interface AskedLine {
  shellId: string;
  line: string;
}

export const TERMINAL_QUERY_KEYS = {
  root: ["terminal"] as const,
  shells: () => [...TERMINAL_QUERY_KEYS.root, "shells"] as const,
  links: (asked: AskedLine) => [...TERMINAL_QUERY_KEYS.root, "links", asked] as const,
};

/** The name of Go's stream that shows a shell, which is terminal.StreamShell. */
export const SHELL_STREAM = "shell";

/** The shells that run, in the order they started. */
export const shellsQuery = defineQueryOptions({
  key: TERMINAL_QUERY_KEYS.shells(),
  query: async () => (await Service.ListShells()) ?? [],
});

/** The files of the open workspace that a line of a shell's output names with a line number. */
export const shellLinksQuery = defineQueryOptions((asked: AskedLine) => ({
  key: TERMINAL_QUERY_KEYS.links(asked),
  query: async () => (await Service.ListSites(asked.shellId, asked.line)) ?? [],
}));

/** Starts a shell, and gives it running. */
export const useStartShell = defineMutation({
  mutation: (started: NewShell) => Service.StartShell(started),
});

export const useCloseShell = defineMutation({
  mutation: (shellId: string) => Service.CloseShell(shellId),
});

/** A file to name to an agent running in a shell. */
interface SentFile {
  shellId: string;
  path: string;
}

/** Types into a shell the text that names a file to an agent running there. */
export const useSendFile = defineMutation({
  mutation: (sent: SentFile) => Service.SendFile(sent.shellId, sent.path),
});
