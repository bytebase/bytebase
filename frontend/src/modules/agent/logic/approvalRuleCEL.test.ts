// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { beforeEach, expect, test, vi } from "vitest";
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { CelService } from "@/types/proto-es/v1/cel_service_pb";
import { createApprovalDraftCELConverters } from "./approvalRuleCEL";

const mocks = vi.hoisted(() => ({
  parse: vi.fn(),
  deparse: vi.fn(),
  refresh: vi.fn(),
}));
vi.mock("@/api", () => ({
  celServiceClientConnect: {
    batchParse: mocks.parse,
    batchDeparse: mocks.deparse,
  },
}));
vi.mock("@/api/refreshToken", () => ({ refreshTokens: mocks.refresh }));
vi.mock("@/app/router", () => ({
  router: {
    currentRoute: { value: { name: "workspace.custom-approval" } },
    push: vi.fn(),
  },
}));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));

const boolean = (value: boolean, id = 1n) =>
  create(ExprSchema, {
    id,
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "boolValue", value } },
    },
  });
const converters = (check = () => {}) =>
  createApprovalDraftCELConverters(check);
beforeEach(() => {
  mocks.parse.mockReset().mockResolvedValue({ expressions: [boolean(true)] });
  mocks.deparse.mockReset().mockResolvedValue({ expressions: ["true"] });
  mocks.refresh.mockReset().mockResolvedValue(undefined);
});

test("parses approval conditions without changing their values", async () => {
  expect(await converters().parse(["true"])).toEqual([boolean(true)]);
});

test("deparses approval conditions without changing their values", async () => {
  expect(await converters().deparse([boolean(true)])).toEqual(["true"]);
});

test("roundtrips an approval condition while ignoring source-position IDs", async () => {
  mocks.deparse.mockResolvedValue({ expressions: [" true "] });
  mocks.parse.mockResolvedValue({ expressions: [boolean(true, 99n)] });
  expect(await converters().deparseLosslessly(boolean(true))).toBe("true");
  expect(mocks.parse.mock.calls[0][0].expressions).toEqual(["true"]);
});

test.each([
  { expressions: [] },
  { expressions: [boolean(true), boolean(false)] },
  { expressions: [create(ExprSchema)] },
])("rejects malformed parse results %#", async ({ expressions }) => {
  mocks.parse.mockResolvedValue({ expressions });
  await expect(converters().parse(["true"])).rejects.toThrow(/parsed/);
});

test.each([
  { expressions: [] },
  { expressions: ["true", "false"] },
  { expressions: [""] },
  { expressions: ["   "] },
])("rejects malformed deparse results %#", async ({ expressions }) => {
  mocks.deparse.mockResolvedValue({ expressions });
  await expect(converters().deparse([boolean(true)])).rejects.toThrow(
    /converted/
  );
});

test.each(["parse", "deparse"] as const)(
  "does not dispatch %s after its owner becomes stale",
  async (operation) => {
    const conversion = converters(() => {
      throw new Error("Owner changed");
    });
    const pending =
      operation === "parse"
        ? conversion.parse(["true"])
        : conversion.deparse([boolean(true)]);
    await expect(pending).rejects.toThrow("Owner changed");
    expect(mocks.parse).not.toHaveBeenCalled();
    expect(mocks.deparse).not.toHaveBeenCalled();
  }
);

test.each(["parse", "deparse"] as const)(
  "does not return %s data to a changed owner",
  async (operation) => {
    let current = true;
    mocks[operation].mockImplementation(async () => {
      current = false;
      return {
        expressions: operation === "parse" ? [boolean(true)] : ["true"],
      };
    });
    const conversion = converters(() => {
      if (!current) throw new Error("Owner changed");
    });
    await expect(
      operation === "parse"
        ? conversion.parse(["true"])
        : conversion.deparse([boolean(true)])
    ).rejects.toThrow("Owner changed");
  }
);

test("does not parse a roundtrip after permission is lost during deparse", async () => {
  let allowed = true;
  mocks.deparse.mockImplementation(async () => {
    allowed = false;
    return { expressions: ["true"] };
  });
  await expect(
    converters(() => {
      if (!allowed) throw new Error("Permission lost");
    }).deparseLosslessly(boolean(true))
  ).rejects.toThrow("Permission lost");
  expect(mocks.parse).not.toHaveBeenCalled();
});

test("rejects a roundtrip that changes the Boolean condition", async () => {
  mocks.parse.mockResolvedValue({ expressions: [boolean(false)] });
  await expect(converters().deparseLosslessly(boolean(true))).rejects.toThrow(
    /changed|lossless/
  );
});

test("rejects rounding a wide integer during conversion", async () => {
  const integer = (value: bigint) =>
    create(ExprSchema, {
      exprKind: {
        case: "constExpr",
        value: { constantKind: { case: "int64Value", value } },
      },
    });
  mocks.deparse.mockResolvedValue({ expressions: ["9007199254740992"] });
  mocks.parse.mockResolvedValue({ expressions: [integer(9007199254740992n)] });
  await expect(
    converters().deparseLosslessly(integer(9007199254740993n))
  ).rejects.toThrow(/changed|lossless/);
});

test.each(["x".repeat(20_001), `true\0`, `${" ".repeat(20_000)}true`])(
  "rejects oversized or NUL-containing conditions before parsing %#",
  async (condition) => {
    mocks.deparse.mockResolvedValue({ expressions: [condition] });
    await expect(
      converters().deparseLosslessly(boolean(true))
    ).rejects.toThrow();
    expect(mocks.parse).not.toHaveBeenCalled();
  }
);

test("accepts a condition at the size boundary before trimming", async () => {
  mocks.deparse.mockResolvedValue({
    expressions: [`${" ".repeat(19_996)}true`],
  });
  expect(await converters().deparseLosslessly(boolean(true))).toBe("true");
});

test.each(["parse", "deparse"] as const)(
  "does not refresh authentication or replay %s requests",
  async (operation) => {
    const dispatch = vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            code: "unauthenticated",
            message: "Session expired",
          }),
          { status: 401, headers: { "content-type": "application/json" } }
        )
    );
    const client = createClient(
      CelService,
      createConnectTransport({
        baseUrl: "http://localhost",
        useBinaryFormat: false,
        interceptors: [authInterceptor],
        fetch: dispatch,
      })
    );
    if (operation === "parse")
      mocks.parse.mockImplementation((request, options) =>
        client.batchParse(request, options)
      );
    else
      mocks.deparse.mockImplementation((request, options) =>
        client.batchDeparse(request, options)
      );
    const conversion = converters();
    await expect(
      operation === "parse"
        ? conversion.parse(["true"])
        : conversion.deparse([boolean(true)])
    ).rejects.toMatchObject({ code: Code.Unauthenticated });
    expect(dispatch).toHaveBeenCalledOnce();
    expect(mocks.refresh).not.toHaveBeenCalled();
  }
);
