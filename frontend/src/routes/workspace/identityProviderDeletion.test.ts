import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { AuthenticationInfoSchema } from "@/types/proto-es/v1/auth_service_pb";
import { wouldRemoveLastSignInPath } from "./identityProviderDeletion";

describe("wouldRemoveLastSignInPath", () => {
  test.each([
    [true, false, false, ["idps/one"], true],
    [false, false, false, ["idps/one"], false],
    [true, true, false, ["idps/one"], false],
    [true, false, true, ["idps/one"], false],
    [true, false, false, ["idps/one", "idps/two"], false],
    [true, false, false, ["idps/two"], false],
  ] as const)(
    "password disabled %s, email code %s, SaaS %s, providers %j: %s",
    (disallowPasswordSignin, allowEmailCodeSignin, saas, names, blocked) => {
      const info = create(AuthenticationInfoSchema, {
        restriction: { disallowPasswordSignin, allowEmailCodeSignin },
        identityProviders: names.map((name) => ({ name })),
      });
      expect(wouldRemoveLastSignInPath(info, "idps/one", saas)).toBe(blocked);
    }
  );
});
