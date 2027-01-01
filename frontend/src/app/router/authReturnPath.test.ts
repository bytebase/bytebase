import { describe, expect, test } from "vitest";
import { authReturnPath } from "./authReturnPath";

describe("authReturnPath", () => {
  test.each([
    "/",
    "/projects/demo/issues?state=open#activity",
    "/projects/my%20project/issues",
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
    "/%2f/example.com",
    "/%2f",
    "/%2f%20",
    "/%09/example.com",
    "/%5cexample.com",
    "/%E0%A4%A",
    "/auth/signin",
    "/%61uth/mfa?mfaTempToken=expired",
    "/projects/%2e%2e/auth/mfa?mfaTempToken=expired",
    "/oauth/callback?state=expired",
    "/oidc/callback",
    "/2fa/setup",
    "/%32fa/setup",
  ])("drops external destinations and authentication loops: %s", (value) => {
    expect(authReturnPath(value)).toBeUndefined();
  });
});
