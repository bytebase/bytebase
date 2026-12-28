import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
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
beforeEach(() => vi.resetAllMocks());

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
