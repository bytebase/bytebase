// @vitest-environment node
import {
  ErrorInfoSchema,
  RetryInfoSchema,
} from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, test } from "vitest";
import { getAgentProviderRetryDelay } from "./providerRetry";

function failure({
  retryable = "true",
  domain = "bytebase.com",
  reason = "AI_PROVIDER_ERROR",
  message = "Provider failed",
  delay,
}: {
  retryable?: string;
  domain?: string;
  reason?: string;
  message?: string;
  delay?: { seconds?: bigint; nanos?: number };
} = {}) {
  return new ConnectError(message, Code.Unknown, undefined, [
    {
      desc: ErrorInfoSchema,
      value: create(ErrorInfoSchema, {
        domain,
        reason,
        metadata: { retryable },
      }),
    },
    ...(delay
      ? [
          {
            desc: RetryInfoSchema,
            value: create(RetryInfoSchema, {
              retryDelay: delay,
            }),
          },
        ]
      : []),
  ]);
}

describe("getAgentProviderRetryDelay", () => {
  test("does not retry a permanent provider error even with a delay", () => {
    expect(
      getAgentProviderRetryDelay(
        failure({ retryable: "false", delay: { seconds: 1n } }),
        1000
      )
    ).toBeUndefined();
  });

  test("uses authoritative metadata instead of incidental HTTP codes in the message", () => {
    expect(
      getAgentProviderRetryDelay(
        failure({ message: "A transient request 400123 failed" }),
        1000
      )
    ).toBe(1000);
  });

  test.each([
    { seconds: 5n, nanos: 0, expected: 5000 },
    { seconds: 0n, nanos: 1, expected: 1 },
    { seconds: 0n, nanos: 1_500_001, expected: 2 },
    { seconds: 30n, nanos: 0, expected: 30_000 },
    { seconds: 0n, nanos: 0, expected: 2000 },
  ])(
    "uses the provider delay $seconds seconds + $nanos nanos",
    ({ seconds, nanos, expected }) => {
      expect(
        getAgentProviderRetryDelay(failure({ delay: { seconds, nanos } }), 2000)
      ).toBe(expected);
    }
  );

  test.each([
    { seconds: 30n, nanos: 1 },
    { seconds: 31n, nanos: 0 },
    { seconds: 9_223_372_036_854_775_807n, nanos: 0 },
    { seconds: -1n, nanos: 0 },
    { seconds: 1n, nanos: -1 },
    { seconds: 0n, nanos: 1_000_000_000 },
    { seconds: 0n, nanos: 0.5 },
  ])(
    "does not retry with an excessive or invalid duration $seconds/$nanos",
    (delay) => {
      expect(
        getAgentProviderRetryDelay(failure({ delay }), 1000)
      ).toBeUndefined();
    }
  );

  test.each([
    {
      domain: "another.example",
      reason: "AI_PROVIDER_ERROR",
      retryable: "true",
    },
    { domain: "bytebase.com", reason: "OTHER_ERROR", retryable: "true" },
    {
      domain: "bytebase.com",
      reason: "AI_PROVIDER_ERROR",
      retryable: "unknown",
    },
  ])(
    "preserves legacy behavior for an unrelated or unclassified detail $domain/$reason/$retryable",
    (details) => {
      expect(
        getAgentProviderRetryDelay(
          failure({ ...details, message: "403 denied" }),
          1000
        )
      ).toBeUndefined();
      expect(getAgentProviderRetryDelay(failure(details), 2000)).toBe(2000);
    }
  );

  test.each(["400", "401", "403", "404"])(
    "preserves old-server non-retry handling for %s",
    (status) => {
      expect(
        getAgentProviderRetryDelay(
          new Error(`Provider returned ${status}`),
          1000
        )
      ).toBeUndefined();
    }
  );

  test("preserves old-server retries and ignores standalone RetryInfo", () => {
    expect(getAgentProviderRetryDelay(new Error("503 unavailable"), 2000)).toBe(
      2000
    );
    const error = new ConnectError("Unavailable", Code.Unavailable, undefined, [
      {
        desc: RetryInfoSchema,
        value: create(RetryInfoSchema, { retryDelay: { seconds: 60n } }),
      },
    ]);
    expect(getAgentProviderRetryDelay(error, 1000)).toBe(1000);
  });
});
