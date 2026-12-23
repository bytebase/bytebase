import {
  ErrorInfoSchema,
  RetryInfoSchema,
} from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { ConnectError } from "@connectrpc/connect";

const MAX_PROVIDER_RETRY_DELAY_MS = 30_000;

export function getAgentProviderRetryDelay(
  error: Error,
  fallbackMs: number
): number | undefined {
  if (error instanceof ConnectError) {
    const details = error
      .findDetails(ErrorInfoSchema)
      .filter(
        (detail) =>
          detail.domain === "bytebase.com" &&
          detail.reason === "AI_PROVIDER_ERROR"
      );
    const retryable =
      details.length === 1 ? details[0].metadata.retryable : undefined;
    if (retryable === "false") return undefined;
    if (retryable === "true") {
      const delays = error.findDetails(RetryInfoSchema);
      if (delays.length > 1) return undefined;
      const delay = delays[0]?.retryDelay;
      if (!delay) return fallbackMs;
      if (
        delay.seconds < 0n ||
        !Number.isInteger(delay.nanos) ||
        delay.nanos < 0 ||
        delay.nanos >= 1_000_000_000
      )
        return undefined;
      const delayMs = Number(delay.seconds) * 1000 + delay.nanos / 1_000_000;
      // Never shorten the provider's required wait to fit the automatic retry window.
      if (!Number.isFinite(delayMs) || delayMs > MAX_PROVIDER_RETRY_DELAY_MS)
        return undefined;
      return delayMs > 0 ? Math.ceil(delayMs) : fallbackMs;
    }
  }
  // Older servers and unclassified failures retain their existing retry behavior.
  return ["400", "401", "403", "404"].some((status) =>
    error.message.includes(status)
  )
    ? undefined
    : fallbackMs;
}

export function waitForAgentProviderRetry(
  delayMs: number,
  signal?: AbortSignal
): Promise<void> {
  return new Promise((resolve, reject) => {
    const abort = () => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", abort);
      reject(new DOMException("Agent loop aborted", "AbortError"));
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", abort);
      resolve();
    }, delayMs);
    signal?.addEventListener("abort", abort, { once: true });
    if (signal?.aborted) abort();
  });
}
