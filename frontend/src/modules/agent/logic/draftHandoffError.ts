export type DraftHandoffFailure = "blocked" | "retryable";

export class DraftHandoffBlockedError extends Error {
  override name = "DraftHandoffBlockedError";
}
