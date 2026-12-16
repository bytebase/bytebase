import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { Permission } from "@/types";
import {
  ignoredCodesContextKey,
  silentContextKey,
  skipErrorNotificationContextKey,
} from "../context-key";

const mocks = vi.hoisted(() => ({
  authStore: {
    unauthenticatedOccurred: false,
    isLoggedIn: true,
  },
  pushNotification: vi.fn(),
  refreshTokens: vi.fn(),
  routerPush: vi.fn(),
  currentRoute: {
    value: {
      name: "workspace.home",
      fullPath: "/instances",
      requiredPermissions: [] as Permission[],
    },
  },
}));

vi.mock("@/lib/i18n", () => ({
  default: {
    t: (key: string) => key,
  },
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/utils/app-store-bridge", () => ({
  appStoreUtilBridge: () => ({
    isLoggedIn: () => mocks.authStore.isLoggedIn,
    setUnauthenticatedOccurred: (v: boolean) => {
      mocks.authStore.unauthenticatedOccurred = v;
    },
  }),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    currentRoute: mocks.currentRoute,
    push: mocks.routerPush,
  },
}));

vi.mock("../refreshToken", () => ({
  refreshTokens: mocks.refreshTokens,
}));

import { authInterceptor } from "./authInterceptorMiddleware";

const createRequest = ({
  methodName = "Chat",
  silent = false,
  skipErrorNotification = false,
  ignoredCodes = [],
}: {
  methodName?: string;
  silent?: boolean;
  skipErrorNotification?: boolean;
  ignoredCodes?: Code[];
} = {}) =>
  ({
    contextValues: createContextValues()
      .set(silentContextKey, silent)
      .set(skipErrorNotificationContextKey, skipErrorNotification)
      .set(ignoredCodesContextKey, ignoredCodes),
    method: { name: methodName },
    service: { name: "TestService", typeName: "bytebase.v1.TestService" },
  }) as never;

describe("authInterceptor", () => {
  beforeEach(() => {
    mocks.authStore.unauthenticatedOccurred = false;
    mocks.authStore.isLoggedIn = true;
    mocks.pushNotification.mockReset();
    mocks.refreshTokens.mockReset();
    mocks.routerPush.mockReset();
    mocks.currentRoute.value = {
      name: "workspace.home",
      fullPath: "/instances",
      requiredPermissions: [],
    };
  });

  test("refreshes and retries silent unauthenticated requests", async () => {
    const next = vi
      .fn()
      .mockRejectedValueOnce(
        new ConnectError("access token not found", Code.Unauthenticated)
      )
      .mockResolvedValueOnce({ ok: true });
    mocks.refreshTokens.mockResolvedValue(undefined);

    const result = await authInterceptor(next)(createRequest({ silent: true }));

    expect(result).toEqual({ ok: true });
    expect(mocks.refreshTokens).toHaveBeenCalledTimes(1);
    expect(next).toHaveBeenCalledTimes(2);
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
  });

  test("recovers worker startup before marking the session expired", async () => {
    const { refreshTokensInWorker } = await import(
      "../refreshTokenSharedWorker"
    );
    const refreshRequests = vi.fn();
    let attempts = 0;
    class StartupWorker extends EventTarget {
      port = Object.assign(new EventTarget(), {
        start: vi.fn(),
        close: vi.fn(),
        postMessage: () => {
          refreshRequests();
          queueMicrotask(() =>
            this.port.dispatchEvent(new MessageEvent("message", { data: {} }))
          );
        },
      });
      constructor() {
        super();
        const fail = ++attempts === 1;
        queueMicrotask(() => {
          if (fail) this.dispatchEvent(new Event("error"));
          else {
            this.port.dispatchEvent(
              new MessageEvent("message", { data: { ready: true } })
            );
          }
        });
      }
    }
    vi.stubGlobal("SharedWorker", StartupWorker);
    mocks.refreshTokens.mockImplementation(refreshTokensInWorker);
    const next = vi
      .fn()
      .mockRejectedValueOnce(
        new ConnectError("access token not found", Code.Unauthenticated)
      )
      .mockResolvedValueOnce({ ok: true });
    try {
      await expect(authInterceptor(next)(createRequest())).resolves.toEqual({
        ok: true,
      });
      expect(attempts).toBe(2);
      expect(refreshRequests).toHaveBeenCalledTimes(1);
      expect(next).toHaveBeenCalledTimes(2);
      expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
      expect(mocks.pushNotification).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  test.each([false, true])(
    "startup exhaustion preserves the session and later recovers (silent=%s)",
    async (silent) => {
      vi.resetModules();
      const { refreshTokensInWorker } = await import(
        "../refreshTokenSharedWorker"
      );
      const { authInterceptor: interceptor } = await import(
        "./authInterceptorMiddleware"
      );
      let attempts = 0;
      let available = false;
      const refreshRequests = vi.fn();
      class StartupWorker extends EventTarget {
        port = Object.assign(new EventTarget(), {
          start: vi.fn(),
          close: vi.fn(),
          postMessage: () => {
            refreshRequests();
            queueMicrotask(() =>
              this.port.dispatchEvent(new MessageEvent("message", { data: {} }))
            );
          },
        });
        constructor() {
          super();
          attempts++;
          queueMicrotask(() => {
            if (!available) this.dispatchEvent(new Event("error"));
            else
              this.port.dispatchEvent(
                new MessageEvent("message", { data: { ready: true } })
              );
          });
        }
      }
      vi.stubGlobal("SharedWorker", StartupWorker);
      mocks.refreshTokens.mockImplementation(refreshTokensInWorker);
      const next = vi
        .fn()
        .mockRejectedValue(
          new ConnectError("access token expired", Code.Unauthenticated)
        );
      try {
        for (let outage = 0; outage < 2; outage++) {
          await expect(
            interceptor(next)(createRequest({ silent }))
          ).rejects.toMatchObject({ code: Code.Unavailable });
          expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
          expect(mocks.pushNotification).not.toHaveBeenCalled();
          expect(refreshRequests).not.toHaveBeenCalled();
        }
        expect(attempts).toBe(6);
        available = true;
        next
          .mockRejectedValueOnce(
            new ConnectError("access token expired", Code.Unauthenticated)
          )
          .mockResolvedValueOnce({ ok: true });
        await expect(
          interceptor(next)(createRequest({ silent }))
        ).resolves.toEqual({ ok: true });
        expect(refreshRequests).toHaveBeenCalledTimes(1);
        expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
        expect(mocks.pushNotification).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllGlobals();
      }
    }
  );

  test("propagates an unavailable refresh without expiring the session or replaying the request", async () => {
    const next = vi
      .fn()
      .mockRejectedValue(new ConnectError("expired", Code.Unauthenticated));
    const unavailable = new ConnectError(
      "policy unavailable",
      Code.Unavailable
    );
    mocks.refreshTokens.mockRejectedValueOnce(unavailable);

    await expect(authInterceptor(next)(createRequest())).rejects.toBe(
      unavailable
    );

    expect(next).toHaveBeenCalledOnce();
    expect(mocks.refreshTokens).toHaveBeenCalledOnce();
    expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("keeps silent unauthenticated refresh failures notification-free", async () => {
    const next = vi
      .fn()
      .mockRejectedValue(
        new ConnectError("access token not found", Code.Unauthenticated)
      );
    mocks.refreshTokens.mockRejectedValue(new Error("refresh failed"));

    await expect(
      authInterceptor(next)(createRequest({ silent: true }))
    ).rejects.toMatchObject({ code: Code.Unauthenticated });

    expect(mocks.refreshTokens).toHaveBeenCalledTimes(1);
    expect(mocks.authStore.unauthenticatedOccurred).toBe(true);
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("notifies on non-silent unauthenticated refresh failure", async () => {
    const next = vi
      .fn()
      .mockRejectedValue(
        new ConnectError("access token not found", Code.Unauthenticated)
      );
    mocks.refreshTokens.mockRejectedValue(new Error("refresh failed"));

    await expect(authInterceptor(next)(createRequest())).rejects.toMatchObject({
      code: Code.Unauthenticated,
    });

    expect(mocks.authStore.unauthenticatedOccurred).toBe(true);
    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    expect(mocks.pushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "WARN",
      title: "auth.token-expired-title",
      description: "auth.token-expired-description",
    });
  });

  test("preserves ignored unauthenticated codes", async () => {
    const next = vi
      .fn()
      .mockRejectedValue(
        new ConnectError("access token not found", Code.Unauthenticated)
      );

    await expect(
      authInterceptor(next)(
        createRequest({ ignoredCodes: [Code.Unauthenticated] })
      )
    ).rejects.toMatchObject({ code: Code.Unauthenticated });

    expect(mocks.refreshTokens).not.toHaveBeenCalled();
    expect(mocks.authStore.unauthenticatedOccurred).toBe(false);
  });

  test("keeps permission denied redirects gated by silent mode", async () => {
    const error = new ConnectError("forbidden", Code.PermissionDenied);
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      authInterceptor(next)(createRequest({ silent: true }))
    ).rejects.toMatchObject({ code: Code.PermissionDenied });
    expect(mocks.routerPush).not.toHaveBeenCalled();

    await expect(authInterceptor(next)(createRequest())).rejects.toMatchObject({
      code: Code.PermissionDenied,
    });
    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "error.403",
      query: {
        from: "/instances",
        api: "/bytebase.v1.TestService/Chat",
        permissions: "",
        resources: "",
      },
    });
  });

  test("keeps redirects and session notices when the caller reports the error", async () => {
    const request = createRequest({ skipErrorNotification: true });

    const denied = vi
      .fn()
      .mockRejectedValue(new ConnectError("forbidden", Code.PermissionDenied));
    await expect(authInterceptor(denied)(request)).rejects.toMatchObject({
      code: Code.PermissionDenied,
    });
    expect(mocks.routerPush).toHaveBeenCalledWith(
      expect.objectContaining({ name: "error.403" })
    );

    const expired = vi
      .fn()
      .mockRejectedValue(
        new ConnectError("access token not found", Code.Unauthenticated)
      );
    mocks.refreshTokens.mockRejectedValue(new Error("refresh failed"));
    await expect(authInterceptor(expired)(request)).rejects.toMatchObject({
      code: Code.Unauthenticated,
    });
    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ title: "auth.token-expired-title" })
    );
  });

  test("does not leave sign-in for a rejected web login", async () => {
    const error = new ConnectError(
      "only users can use web login",
      Code.PermissionDenied
    );
    const next = vi.fn().mockRejectedValue(error);

    await expect(
      authInterceptor(next)(createRequest({ methodName: "Login" }))
    ).rejects.toBe(error);

    expect(mocks.routerPush).not.toHaveBeenCalled();
  });

  test("builds a permission denied route query from request and route metadata", async () => {
    mocks.currentRoute.value = {
      name: "workspace.database",
      fullPath: "/databases?q=project:unassigned",
      requiredPermissions: ["bb.databases.list"],
    };
    const error = new ConnectError(
      'user does not have permission "bb.databases.list"',
      Code.PermissionDenied
    );
    const next = vi.fn().mockRejectedValue(error);

    await expect(authInterceptor(next)(createRequest())).rejects.toMatchObject({
      code: Code.PermissionDenied,
    });

    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "error.403",
      query: {
        from: "/databases?q=project:unassigned",
        api: "/bytebase.v1.TestService/Chat",
        permissions: "bb.databases.list",
        resources: "",
      },
    });
  });
});
