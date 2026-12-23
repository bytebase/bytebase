// @vitest-environment node
import { ErrorInfoSchema } from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  ignoredCodesContextKey,
  silentContextKey,
  skipErrorNotificationContextKey,
} from "../context-key";

const mocks = vi.hoisted(() => ({
  pushNotification: vi.fn(),
  canManage: vi.fn(),
  currentRoute: {
    value: {
      name: "workspace.database",
    },
  },
}));

vi.mock("@/lib/i18n", () => ({
  default: {
    t: (
      key: string,
      values?: { count: number; limit: number; increase: number }
    ) => (values ? `${values.count}/${values.limit} +${values.increase}` : key),
  },
}));

vi.mock("@/app/router", () => ({
  router: {
    currentRoute: mocks.currentRoute,
  },
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/utils/iam/permission", () => ({
  hasWorkspacePermissionV2: mocks.canManage,
}));

import { errorNotificationInterceptor } from "./errorNotificationMiddleware";

const createRequest = ({
  silent = false,
  skipErrorNotification = false,
  ignoredCodes = [],
  methodName = "ListDatabases",
}: {
  silent?: boolean;
  skipErrorNotification?: boolean;
  ignoredCodes?: Code[];
  methodName?: string;
} = {}) =>
  ({
    contextValues: createContextValues()
      .set(silentContextKey, silent)
      .set(skipErrorNotificationContextKey, skipErrorNotification)
      .set(ignoredCodesContextKey, ignoredCodes),
    method: { name: methodName },
    service: { name: "DatabaseService" },
  }) as never;

describe("errorNotificationInterceptor", () => {
  const capacityError = (
    resource: string,
    domain = "bytebase.com",
    increase = "2"
  ) =>
    new ConnectError("capacity", Code.ResourceExhausted, undefined, [
      {
        desc: ErrorInfoSchema,
        value: create(ErrorInfoSchema, {
          domain,
          reason: "CAPACITY_EXCEEDED",
          metadata: { resource, count: "15", limit: "10", increase },
        }),
      },
    ]);
  beforeEach(() => {
    mocks.pushNotification.mockReset();
    mocks.canManage.mockReset();
    mocks.currentRoute.value = {
      name: "workspace.database",
    };
  });

  test.each([
    ["seats", true, "subscription.usage.manage-seats"],
    ["seats", false, "subscription.usage.free-seats"],
    ["instances", true, "instance.neon.import.failed.limit-help"],
    ["activatedInstances", true, "subscription.usage.free-activations"],
  ] as const)(
    "reports committed %s usage and scoped recovery for manager=%s",
    async (resource, manager, help) => {
      mocks.canManage.mockReturnValue(manager);
      const error = capacityError(resource);
      const next = vi.fn().mockRejectedValue(error);
      await expect(
        errorNotificationInterceptor(next)(createRequest())
      ).rejects.toBe(error);
      expect(next).toHaveBeenCalledTimes(1);
      const [notification] = mocks.pushNotification.mock.calls[0];
      expect(notification.description).toBe(`15/10 +2 ${help}`);
      expect(notification.link).toBe(
        manager && resource === "seats" ? "/setting/subscription" : undefined
      );
    }
  );

  test("does not treat throttling or untrusted details as a seat shortage", async () => {
    for (const error of [
      new ConnectError("slow down", Code.ResourceExhausted),
      capacityError("seats", "example.com"),
      capacityError("seats", "bytebase.com", "-2"),
      capacityError("unknown"),
    ]) {
      await expect(
        errorNotificationInterceptor(vi.fn().mockRejectedValue(error))(
          createRequest()
        )
      ).rejects.toBe(error);
      expect(mocks.pushNotification).toHaveBeenLastCalledWith(
        expect.objectContaining({ description: error.message })
      );
    }
    expect(mocks.canManage).not.toHaveBeenCalled();
  });

  test("does not toast permission errors that navigate to the guard page", async () => {
    const error = new ConnectError(
      'user does not have permission "bb.databases.list"',
      Code.PermissionDenied
    );
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      errorNotificationInterceptor(next)(createRequest())
    ).rejects.toMatchObject({ code: Code.PermissionDenied });

    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("shows a rejected web login as a sign-in error", async () => {
    const error = new ConnectError(
      "only users can use web login",
      Code.PermissionDenied
    );
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      errorNotificationInterceptor(next)(createRequest({ methodName: "Login" }))
    ).rejects.toBe(error);

    expect(mocks.pushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "auth.sign-in.failed",
      description: "only users can use web login",
    });
  });

  test("still toasts non-permission request failures", async () => {
    const error = new ConnectError("failed", Code.Internal);
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      errorNotificationInterceptor(next)(createRequest())
    ).rejects.toMatchObject({ code: Code.Internal });

    expect(mocks.pushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "Code 13: Internal",
      description: "[internal] failed",
    });
  });

  test("does not toast a silent request failure", async () => {
    const error = new ConnectError("failed", Code.Internal);
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      errorNotificationInterceptor(next)(createRequest({ silent: true }))
    ).rejects.toBe(error);

    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("leaves the toast to a caller that reports the failure itself", async () => {
    const error = new ConnectError("failed", Code.Internal);
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      errorNotificationInterceptor(next)(
        createRequest({ skipErrorNotification: true })
      )
    ).rejects.toBe(error);

    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });
});
