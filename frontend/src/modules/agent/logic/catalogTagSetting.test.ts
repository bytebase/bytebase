// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import { SettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import { readCatalogTagSetting } from "./catalogTagSetting";

const mocks = vi.hoisted(() => ({ getSetting: vi.fn() }));

vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
}));

describe("readCatalogTagSetting", () => {
  beforeEach(() => {
    mocks.getSetting.mockReset();
  });

  test("returns the freshly read catalog tags", async () => {
    const setting = create(SettingSchema, {
      name: "settings/CATALOG_TAGS",
      value: {
        value: {
          case: "catalogTags",
          value: {
            semanticTypes: [{ id: "bb.email", title: "Email" }],
            levels: [{ level: 1, title: "Level 1" }],
          },
        },
      },
    });
    mocks.getSetting.mockResolvedValue(setting);

    const result = await readCatalogTagSetting();

    expect(result.semanticTypes.map((type) => type.id)).toEqual(["bb.email"]);
    expect(result.levels.map((level) => level.level)).toEqual([1]);
    const [request, options] = mocks.getSetting.mock.calls[0];
    expect(request.name).toBe("settings/CATALOG_TAGS");
    expect(options.contextValues.get(silentContextKey)).toBe(true);
  });

  test.each([Code.NotFound, Code.PermissionDenied, Code.Unavailable])(
    "preserves a failed read with code %s",
    async (code) => {
      const error = new ConnectError("read failed", code);
      mocks.getSetting.mockRejectedValue(error);

      await expect(readCatalogTagSetting()).rejects.toBe(error);
    }
  );

  test("rejects a malformed successful response", async () => {
    mocks.getSetting.mockResolvedValue(
      create(SettingSchema, { name: "settings/CATALOG_TAGS" })
    );

    await expect(readCatalogTagSetting()).rejects.toThrow(
      "could not be verified"
    );
  });
});
