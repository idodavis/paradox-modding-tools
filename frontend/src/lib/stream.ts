import { JSONStream } from "@wailsio/runtime";

/**
 * Opens a stream of Go's by its name and one first message, and returns what it sends, piece by
 * piece, until Go ends it. It is what a streamed query reads:
 * `streamedQuery({ stream: ({ signal }) => readStream("search", request, signal) })`. Aborting the
 * signal closes the stream, which stops the work on Go's side.
 */
export async function* readStream<Piece>(name: string, request: unknown, signal: AbortSignal) {
  const socket = JSONStream(name);
  const pieces: Piece[] = [];
  let isEnded = false;
  let failure: Error | undefined;
  let wake = () => {};

  socket.addEventListener("open", () => socket.send(request));
  socket.addEventListener("message", (event: MessageEvent<Piece>) => {
    pieces.push(event.data);
    wake();
  });
  socket.addEventListener("error", () => {
    failure = new Error(`the stream ${name} failed`);
    wake();
  });
  socket.addEventListener("close", () => {
    isEnded = true;
    wake();
  });
  signal.addEventListener("abort", () => socket.close());

  try {
    for (;;) {
      if (pieces.length > 0) {
        yield* pieces.splice(0);
      } else if (failure !== undefined) {
        throw failure;
      } else if (isEnded) {
        return;
      } else {
        await new Promise<void>((resolve) => (wake = resolve));
      }
    }
  } finally {
    socket.close();
  }
}
