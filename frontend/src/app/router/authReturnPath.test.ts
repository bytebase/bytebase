import { describe, expect, test } from "vitest";
import { authReturnPath } from "./authReturnPath";

describe("authReturnPath", () => {
  test.each([
    "/",
    "/projects/demo/issues?state=open#activity",
    "/oauth2/consent?redirect_uri=https%3A%2F%2Fexample.com%2Fcallback",
  ])("preserves the original application destination: %s", (value) => {
    expect(authReturnPath(value)).toBe(value);
  });

  test.each([
    undefined,
    ["/projects", "/instances"],
    "https://example.com",
    "//example.com",
    "/\\example.com",
    "/\t/example.com",
    "/a/..//example.com",
    "/auth/signin",
    "/projects/%2e%2e/auth/mfa?mfaTempToken=expired",
    "/oauth/callback?state=expired",
    "/oidc/callback",
    "/2fa/setup",
  ])("drops external destinations and authentication loops: %s", (value) => {
    expect(authReturnPath(value)).toBeUndefined();
  });
});
