import { create } from "@bufbuild/protobuf";
import { DurationSchema, FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, expect, test, vi } from "vitest";
import { saveProfile } from "./useSettingSection";

const app = vi.hoisted(() => ({
  updateWorkspaceProfile: vi.fn(),
  loadWorkspaceProfile: vi.fn(),
  fetchServerInfo: vi.fn(),
}));
vi.mock("@/stores/app", () => ({ useAppStore: { getState: () => app } }));
const request = {
  payload: { disallowSignup: true },
  updateMask: create(FieldMaskSchema, {
    paths: ["value.workspace_profile.disallow_signup"],
  }),
};
beforeEach(() => {
  vi.resetAllMocks();
  app.fetchServerInfo.mockResolvedValue(undefined);
});

test("verifies the submitted field after a lost response, without resubmitting", async () => {
  app.updateWorkspaceProfile.mockRejectedValueOnce(
    new ConnectError("lost", Code.Unavailable)
  );
  app.loadWorkspaceProfile.mockResolvedValueOnce({
    disallowSignup: true,
    watermark: false,
  });
  app.fetchServerInfo.mockRejectedValueOnce(new Error("actuator unavailable"));
  await saveProfile(request);
  expect(app.updateWorkspaceProfile).toHaveBeenCalledOnce();
  expect(app.loadWorkspaceProfile).toHaveBeenCalledExactlyOnceWith(true, {
    byCaller: true,
  });
  expect(app.fetchServerInfo).toHaveBeenCalledOnce();
});
test.each([undefined, { disallowSignup: false }])(
  "preserves an unconfirmed result when the read returns %j",
  async (profile) => {
    const error = new ConnectError("lost", Code.DeadlineExceeded);
    app.updateWorkspaceProfile.mockRejectedValueOnce(error);
    app.loadWorkspaceProfile.mockResolvedValueOnce(profile);
    await expect(saveProfile(request)).rejects.toBe(error);
    expect(app.updateWorkspaceProfile).toHaveBeenCalledOnce();
  }
);

test.each([
  ["maximumRoleExpiration", "maximum_role_expiration"],
  ["maximumRequestExpiration", "maximum_request_expiration"],
] as const)(
  "confirms an unset %s only for an unlimited duration",
  async (key, path) => {
    const lost = new ConnectError("lost", Code.Unavailable);
    app.updateWorkspaceProfile.mockRejectedValue(lost);
    app.loadWorkspaceProfile.mockResolvedValue({});
    const save = (seconds: bigint, nanos = 0) =>
      saveProfile({
        payload: { [key]: create(DurationSchema, { seconds, nanos }) },
        updateMask: create(FieldMaskSchema, {
          paths: ["value.workspace_profile." + path],
        }),
      });
    await save(0n);
    expect(app.updateWorkspaceProfile).toHaveBeenCalledOnce();
    await expect(save(86400n)).rejects.toBe(lost);
    await expect(save(0n, 1)).rejects.toBe(lost);
    app.loadWorkspaceProfile.mockResolvedValue({
      [key]: create(DurationSchema, { seconds: 86400n }),
    });
    await expect(save(0n)).rejects.toBe(lost);
  }
);

test("confirms the server-normalized URL but not a different path", async () => {
  const lost = new ConnectError("lost", Code.Unavailable);
  app.updateWorkspaceProfile.mockRejectedValue(lost);
  app.loadWorkspaceProfile.mockResolvedValue({
    externalUrl: "https://example.com/App",
  });
  const save = (externalUrl: string) =>
    saveProfile({
      payload: { externalUrl },
      updateMask: create(FieldMaskSchema, {
        paths: ["value.workspace_profile.external_url"],
      }),
    });
  await save("https://EXAMPLE.COM:443/App/");
  expect(app.updateWorkspaceProfile).toHaveBeenCalledOnce();
  await expect(save("https://example.com/app")).rejects.toBe(lost);
  await expect(save("https://example.com/other/../App")).rejects.toBe(lost);
});
