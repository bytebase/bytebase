import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { skipErrorNotificationContextKey } from "@/api/context-key";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import {
  AISettingSchema,
  Setting_SettingName,
  SettingSchema,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { createWorkspaceSlice } from "./workspace";

const mocks = vi.hoisted(() => ({
  updateSetting: vi.fn(),
}));

vi.mock("@/api", () => ({
  settingServiceClientConnect: { updateSetting: mocks.updateSetting },
}));
vi.mock("@/stores/workspaceSwitchChannel", () => ({
  workspaceSwitchChannel: { addEventListener: vi.fn() },
}));

const createStore = () => {
  const state: Record<string, unknown> = {};
  const set = (updater: unknown) => {
    const patch =
      typeof updater === "function"
        ? (updater as (value: typeof state) => object)(state)
        : updater;
    Object.assign(state, patch);
  };
  Object.assign(
    state,
    createWorkspaceSlice(set as never, (() => state) as never, {} as never)
  );
  state.serverInfo = create(ActuatorInfoSchema, { aiEnabled: false });
  return state as ReturnType<typeof createWorkspaceSlice>;
};

const aiSetting = (enabled: boolean, sqlReviewEnabled = false) =>
  create(SettingSchema, {
    name: "settings/AI",
    value: create(SettingValueSchema, {
      value: {
        case: "ai",
        value: create(AISettingSchema, { enabled, sqlReviewEnabled }),
      },
    }),
  });

test("only suppresses setting error toasts when the caller reports the failure", async () => {
  const store = createStore();
  const request = {
    name: Setting_SettingName.SEMANTIC_TYPES,
    value: create(SettingValueSchema),
  };
  mocks.updateSetting.mockResolvedValueOnce(create(SettingSchema));
  mocks.updateSetting.mockResolvedValueOnce(create(SettingSchema));
  await store.upsertSetting(request, { byCaller: true });
  await store.upsertSetting(request);
  const [reported, ordinary] = mocks.updateSetting.mock.calls;
  expect(reported[1].contextValues.get(skipErrorNotificationContextKey)).toBe(
    true
  );
  expect(
    ordinary[1]?.contextValues.get(skipErrorNotificationContextKey)
  ).not.toBe(true);
});

test.each([false, true])(
  "delegates environment deletion errors only on request: %s",
  async (byCaller) => {
    const store = createStore();
    const report = byCaller ? { byCaller } : undefined;
    mocks.updateSetting.mockRejectedValueOnce(new Error("unavailable"));
    await expect(
      store.deleteEnvironment("environments/development", report)
    ).rejects.toThrow("unavailable");
    const options = mocks.updateSetting.mock.lastCall?.[1];
    expect(options?.contextValues.get(skipErrorNotificationContextKey)).toBe(
      report?.byCaller
    );
  }
);

describe("workspace AI setting cache", () => {
  beforeEach(() => vi.clearAllMocks());

  test("updates Ask AI availability from a successful setting response", async () => {
    const store = createStore();
    const enabled = aiSetting(true);
    mocks.updateSetting.mockResolvedValueOnce(enabled);

    await store.upsertSetting({
      name: Setting_SettingName.AI,
      value: enabled.value!,
    });

    expect(store.serverInfo?.aiEnabled).toBe(true);
    expect(store.settingsByName[enabled.name]).toBe(enabled);

    const disabled = aiSetting(false);
    mocks.updateSetting.mockResolvedValueOnce(disabled);
    await store.upsertSetting({
      name: Setting_SettingName.AI,
      value: disabled.value!,
    });
    expect(store.serverInfo?.aiEnabled).toBe(false);
  });

  test("updates the AI SQL review switch from a successful setting response", async () => {
    const store = createStore();
    const switchedOn = aiSetting(true, true);
    mocks.updateSetting.mockResolvedValueOnce(switchedOn);

    await store.upsertSetting({
      name: Setting_SettingName.AI,
      value: switchedOn.value!,
    });
    expect(store.serverInfo?.aiSqlReviewEnabled).toBe(true);

    const switchedOff = aiSetting(true, false);
    mocks.updateSetting.mockResolvedValueOnce(switchedOff);
    await store.upsertSetting({
      name: Setting_SettingName.AI,
      value: switchedOff.value!,
    });
    expect(store.serverInfo?.aiSqlReviewEnabled).toBe(false);
    expect(store.serverInfo?.aiEnabled).toBe(true);
  });

  test("does not change Ask AI availability when the setting save fails", async () => {
    const store = createStore();
    mocks.updateSetting.mockRejectedValueOnce(new Error("save failed"));

    await expect(
      store.upsertSetting({
        name: Setting_SettingName.AI,
        value: aiSetting(true).value!,
      })
    ).rejects.toThrow("save failed");

    expect(store.serverInfo?.aiEnabled).toBe(false);
  });

  test("does not change Ask AI availability for a validation-only response", async () => {
    const store = createStore();
    const setting = aiSetting(true);
    mocks.updateSetting.mockResolvedValueOnce(setting);

    await store.upsertSetting({
      name: Setting_SettingName.AI,
      value: setting.value!,
      validateOnly: true,
    });

    expect(store.serverInfo?.aiEnabled).toBe(false);
  });
});
