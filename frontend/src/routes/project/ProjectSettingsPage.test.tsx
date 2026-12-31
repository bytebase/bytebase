import {ConnectError,Code} from "@connectrpc/connect";
import {pushNotification} from "@/stores";
import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, within,waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { I18nextProvider } from "react-i18next";
import { afterEach, describe, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { ProjectSettingsPage } from "./ProjectSettingsPage";

const mocks = vi.hoisted(() => ({
  project: undefined as unknown,
  hasPolicy:true,
  canReadSettings: false,
  policyOnly:false,updateProject:vi.fn(),upsertPolicy:vi.fn(),
  archiveProject: vi.fn(),
  restoreProject: vi.fn(),
  deleteProject: vi.fn(),
}));

vi.mock("@/app/router", () => ({
  router: { push: vi.fn(), resolve: () => ({ href: "/approval" }) },
  useCurrentRoute: () => ({ params: { projectId: "sample" } }),
}));
vi.mock("@/hooks/useProjectByName", () => ({
  useProjectByName: () => mocks.project,
}));
vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: () => undefined,
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = {
    projectsByName: {},
    getPolicyByParentAndType:()=>mocks.hasPolicy?{policy:{case:"queryDataPolicy"}}:{},
    getQueryDataPolicyByParent: () => undefined,
    updateProject:mocks.updateProject,upsertPolicy:mocks.upsertPolicy,
    hasFeature: () => true,
    getOrFetchPolicyByParentAndType: vi.fn(),
    archiveProject: mocks.archiveProject,
    restoreProject: mocks.restoreProject,
    deleteProject: mocks.deleteProject,
  };
  return {
    useAppStore: Object.assign(
      <T,>(selector: (value: typeof state) => T) => selector(state),
      { getState: () => state }
    ),
  };
});
vi.mock("@/stores/sqlReview", () => {
  const state = {
    reviewPolicyList: [],
    getReviewPolicyByResouce: () => undefined,
  };
  return {
    useSQLReviewStore: Object.assign(() => state, { getState: () => state }),
  };
});
vi.mock("@/stores/workspaceApprovalSetting", () => ({
  useWorkspaceApprovalSettingStore: { getState: () => ({fetchConfig:async()=>true, getRulesBySource:()=>[]}) },
}));
vi.mock("@/types", () => ({ isDefaultProject: () => false }));
vi.mock("@/utils", async () => ({
  ...await import("@/utils/css"),
  convertLabelsToKVList: () => [],
  MAX_LABEL_VALUE_LENGTH: 63,
  convertKVListToLabels: (entries: { key: string; value: string }[]) =>
    Object.fromEntries(entries.map(({ key, value }) => [key, value])),
  extractProjectResourceName: () => "sample",
  hasProjectPermissionV2: (_project: unknown, permission: string) =>
    mocks.policyOnly?["bb.policies.get","bb.policies.update"].includes(permission):["bb.policies.get","bb.policies.update","bb.projects.delete", "bb.projects.undelete", "bb.projects.update"].includes(permission),
  hasWorkspacePermissionV2: (permission: string) => mocks.canReadSettings && permission === "bb.settings.get",
}));
vi.mock("@/utils/featureGates", () => ({ sqlReviewV2Enabled: () => true }));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/components/ResourceIdField", () => ({ ResourceIdField: () => null }));
vi.mock("@/components/LearnMoreLink",()=>({LearnMoreLink:()=>null}));

afterEach(() => {
  cleanup();mocks.hasPolicy=true;
  mocks.canReadSettings=false;mocks.policyOnly=false;
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

const settings=()=>{
  mocks.project=create(ProjectSchema,{name:"projects/sample",title:"Sample project",state:State.ACTIVE});
  render(<ProjectSettingsPage/>);
  return screen.getByDisplayValue("Sample project");
};
describe("ProjectSettingsPage", () => {
  test("explains duplicate issue labels, names the controls and clears pending input on Cancel", () => {
    settings();
    const input = screen.getByRole("textbox", { name: "Issue Labels" });
    const enter = (value: string) => {
      fireEvent.change(input, { target: { value } });
      fireEvent.keyDown(input, { key: "Enter" });
    };
    enter("Priority");
    expect(screen.getByLabelText("Color for Priority")).toBeEnabled();
    enter(" Priority ");
    expect(input).toHaveAccessibleDescription("This issue label already exists.");
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("button", { name: "Add" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Remove label Priority" }));
    expect(input).not.toHaveAttribute("aria-invalid", "true");
    enter("Priority");
    enter("Priority");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(input).toHaveValue("");
    expect(screen.queryByLabelText("Color for Priority")).not.toBeInTheDocument();
    expect(screen.queryByText("This issue label already exists.")).not.toBeInTheDocument();
  });

  test("validates Name on blur, clears on correction and ignores padding",()=>{
    const input=settings();
    expect(input).toHaveAccessibleName(/^Name/);
    fireEvent.change(input,{target:{value:"  "}});
    expect(input).not.toHaveAttribute("aria-invalid","true");
    expect(screen.getByRole("button",{name:"Update"})).toBeEnabled();
    fireEvent.blur(input);
    expect(input).toHaveAccessibleDescription("Enter a project name");
    fireEvent.change(input,{target:{value:" Sample project "}});
    expect(input).not.toHaveAttribute("aria-describedby");
    expect(screen.queryByRole("button",{name:"Update"})).toBeNull();
    expect(mocks.updateProject).not.toHaveBeenCalled();
  });

  test("locks a pending save and reports a rejected update only once",async()=>{
    const pending=Promise.withResolvers<never>();
    mocks.updateProject.mockReturnValueOnce(pending.promise);
    const input=settings();
    fireEvent.change(input,{target:{value:"  Billing  "}});
    const update=screen.getByRole("button",{name:"Update"});
    fireEvent.click(update);
    expect(screen.getByRole("button",{name:"Cancel"})).toBeDisabled();
    expect(input).toBeDisabled();
    fireEvent.click(update);
    pending.reject(new ConnectError("rejected",Code.PermissionDenied));
    await screen.findByRole("alert");
    expect(mocks.updateProject).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({title:"Billing"}),["title"],{byCaller:true,verify:true});
    expect(pushNotification).not.toHaveBeenCalled();
    expect(input).toHaveValue("  Billing  ");
    expect(update).toBeEnabled();
    fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
    expect(input).toHaveValue("Sample project");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("does not cover the next project's actions with a late success notification", async () => {
    const pending = Promise.withResolvers<unknown>();
    mocks.updateProject.mockReturnValueOnce(pending.promise);
    const input = settings();
    fireEvent.change(input, { target: { value: "Billing" } });
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    expect(mocks.updateProject).toHaveBeenCalledOnce();
    cleanup();
    pending.resolve(create(ProjectSchema, { title: "Billing" }));
    await pending.promise;
    await Promise.resolve();
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("Update reveals all errors and focuses the first remaining invalid field before any writes", () => {
    const name = settings();
    const rows = screen.getAllByDisplayValue("0").find(node => !(node as HTMLInputElement).disabled)!;
    fireEvent.change(rows, { target: { value: "120" } });
    fireEvent.change(name, { target: { value: " " } });
    fireEvent.click(screen.getByRole("button", { name: "Add label" }));
    const key = screen.getByPlaceholderText("Label key...");
    const value = screen.getByPlaceholderText("Label value...");
    fireEvent.change(value, { target: { value: "bad value" } });
    const update = screen.getByRole("button", { name: "Update" });
    expect(update).toBeEnabled();
    fireEvent.click(update);
    expect(name).toHaveFocus();
    expect(name).toHaveAccessibleDescription("Enter a project name");
    expect(key).toHaveAccessibleDescription("Key is required");
    expect(value).toHaveAccessibleDescription(/Use only letters/);
    fireEvent.change(name, { target: { value: "Billing" } });
    fireEvent.click(update);
    expect(key).toHaveFocus();
    fireEvent.change(key, { target: { value: "region" } });
    fireEvent.click(update);
    expect(value).toHaveFocus();
    expect(mocks.updateProject).not.toHaveBeenCalled();
    expect(mocks.upsertPolicy).not.toHaveBeenCalled();
    expect(pushNotification).not.toHaveBeenCalled();
  });

  test("validates project labels on blur and permits empty values", () => {
    settings();
    fireEvent.click(screen.getByRole("button", { name: "Add label" }));
    const key = screen.getByPlaceholderText("Label key...");
    const value = screen.getByPlaceholderText("Label value...");
    fireEvent.change(key, { target: { value: "Invalid" } });
    expect(key).not.toHaveAttribute("aria-invalid");
    fireEvent.blur(key);
    expect(key).toHaveAccessibleDescription(/Start with a lowercase letter/);
    const update = screen.getByRole("button", { name: "Update" });
    expect(update).toBeEnabled();
    fireEvent.change(value, { target: { value: "bad value" } });
    fireEvent.blur(value);
    expect(value).toHaveAccessibleDescription("Use only letters, digits, underscores or hyphens.");
    expect(key).toHaveAccessibleDescription(/^Start with a lowercase letter/);
    fireEvent.change(key, { target: { value: "valid_key" } });
    expect(key).not.toHaveAttribute("aria-describedby");
    expect(update).toBeEnabled();
    fireEvent.change(value, { target: { value: "valid-value" } });
    expect(update).toBeEnabled();
    fireEvent.change(value, { target: { value: "" } });
    expect(update).toBeEnabled();
    expect(mocks.updateProject).not.toHaveBeenCalled();
  });

  test.each([
    [Code.FailedPrecondition, "SharePoint is not configured for this workspace", /Ask a workspace admin/],
    [Code.PermissionDenied, "private details", /Ask an administrator/],
    [Code.FailedPrecondition, "private details", /Not saved: Export destinations/],
  ] as const)("guides a rejected destination without exposing server details (%s, %s)", async (code, message, reason) => {
    settings();
    const url = screen.getByLabelText("SharePoint");
    fireEvent.change(url, { target: { value: "https://example.com/reports" } });
    mocks.updateProject.mockRejectedValueOnce(new ConnectError(message, code));
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(reason);
    expect(alert).not.toHaveTextContent("private details");
    expect(url).toHaveValue("https://example.com/reports");
    expect(pushNotification).not.toHaveBeenCalled();
    expect(mocks.updateProject).toHaveBeenCalledOnce();
  });

  test("reports skipped sections after a partial save without submitting them", async () => {
    const input = settings();
    const rows = screen.getAllByDisplayValue("0").find(node => !(node as HTMLInputElement).disabled)!;
    fireEvent.change(rows, { target: { value: "271" } });
    fireEvent.change(input, { target: { value: "Billing" } });
    fireEvent.change(screen.getByLabelText("SharePoint"), { target: { value: "https://example.com/reports" } });
    mocks.updateProject.mockRejectedValueOnce(new ConnectError("Rejected", Code.InvalidArgument));
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Saved: Maximum SQL result rows");
    expect(alert).toHaveTextContent("Not saved: General, Export destinations.");
    expect(mocks.upsertPolicy).toHaveBeenCalledOnce();
    expect(mocks.updateProject).toHaveBeenCalledOnce();
    expect(mocks.updateProject.mock.calls[0][1]).toEqual(["title"]);
  });

  test("retains the confirmed name and retries just the failed destination",async()=>{
    const input=settings();
    const url=screen.getByLabelText("SharePoint");
    const destination="https://example.com/reports";
    fireEvent.change(input,{target:{value:"Billing"}});
    fireEvent.change(url,{target:{value:destination}});
    mocks.updateProject.mockImplementationOnce(async project=>{mocks.project=project;return project;})
      .mockRejectedValueOnce(new ConnectError("Invalid destination",Code.InvalidArgument))
      .mockImplementationOnce(async project=>{mocks.project=project;return project;});
    fireEvent.click(screen.getByRole("button",{name:"Update"}));
    const alert=await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Saved: General");
    expect(alert).toHaveTextContent("Not saved: Export destinations");
    expect(url).toHaveAccessibleDescription("Invalid destination");
    expect(pushNotification).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    expect(url).toHaveFocus();
    expect(mocks.updateProject).toHaveBeenCalledTimes(2);
    fireEvent.change(url, { target: { value: "https://example.com/corrected" } });
    fireEvent.click(screen.getByRole("button",{name:"Update"}));
    await waitFor(()=>expect(screen.queryByRole("button",{name:"Update"})).toBeNull());
    expect(screen.queryByRole("alert")).toBeNull();
    expect(mocks.updateProject.mock.calls.map(call=>call[1])).toEqual([["title"],["export_setting"],["export_setting"]]);
    expect(screen.queryByRole("button",{name:"Update"})).toBeNull();
  });

  test("does not offer creation to an update-only user when the policy is missing",()=>{
    mocks.policyOnly=true;
    mocks.hasPolicy=false;
    settings();
    for(const field of screen.getAllByDisplayValue("0")) expect(field).toBeDisabled();
    expect(screen.queryByRole("button",{name:"Update"})).toBeNull();
  });

  test("saves only the query policy for a policy-only editor",async()=>{
    mocks.policyOnly=true;
    expect(settings()).toBeDisabled();
    const rows=screen.getAllByDisplayValue("0").find(node=>!(node as HTMLInputElement).disabled)!;
    fireEvent.change(rows,{target:{value:"271"}});
    fireEvent.click(screen.getByRole("button",{name:"Update"}));
    await waitFor(()=>expect(mocks.upsertPolicy).toHaveBeenCalledOnce());
    expect(mocks.upsertPolicy.mock.calls[0][0].policy.policy.value.maximumResultRows).toBe(271);
    expect(mocks.updateProject).not.toHaveBeenCalled();
  });

  test("opens approval details independently of the request role switch", async()=>{
    mocks.canReadSettings=true;
    mocks.project=create(ProjectSchema,{name:"projects/sample",title:"Sample project",state:State.ACTIVE});
    render(<ProjectSettingsPage/>);
    const trigger=await screen.findByRole("button",{name:/Allow request role: No approval flow configured/i});
    const control=screen.getByRole("switch",{name:"Allow request role"});
    const checked=control.getAttribute("aria-checked");
    expect(screen.queryByRole("link",{name:"View approval flow"})).toBeNull();
    fireEvent.click(trigger);
    const link=await screen.findByRole("link",{name:"View approval flow"});
    expect(link).toHaveAttribute("href","/approval");
    expect(trigger).toHaveAttribute("aria-expanded","true");
    fireEvent.keyDown(link,{key:"Escape"});
    await vi.waitFor(()=>expect(trigger).toHaveAttribute("aria-expanded","false"));
    expect(control.getAttribute("aria-checked")).toBe(checked);
  });

  test("does not offer permanent deletion for an active project", () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    render(<ProjectSettingsPage />);

    expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  test("shows concise impacts and the physical sample exception without sample metadata or requests", async () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.DELETED,
    });
    render(<ProjectSettingsPage />);
    const fetch = vi.spyOn(globalThis, "fetch");

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveAccessibleName('Delete "Sample project"?');
    expect(within(dialog).getAllByRole("listitem")).toHaveLength(2);
    expect(within(dialog).getAllByRole("paragraph")).toHaveLength(2);
    expect(dialog).toHaveAccessibleDescription(/permanently deletes this project and its history/i);
    expect(dialog).toHaveAccessibleDescription(/databases on workspace instances move to Unassigned/i);
    expect(dialog).toHaveAccessibleDescription(/project instances.*removed from Bytebase/i);
    expect(dialog).toHaveAccessibleDescription(/connected databases are not dropped; Bytebase sample databases are/i);
    expect(fetch).not.toHaveBeenCalled();
  });

  test.each(["Archive failed", ""])("shows one archive error for %j", async (message) => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    mocks.archiveProject.mockRejectedValueOnce(new Error(message));
    render(<ProjectSettingsPage />);
    fireEvent.click(screen.getByRole("button", { name: "Archive" }));
    const popover = within(await screen.findByRole("dialog"));
    fireEvent.click(popover.getByRole("button", { name: "Archive" }));
    const alert = await popover.findByRole("alert");
    expect(mocks.archiveProject).toHaveBeenCalledWith(mocks.project);
    expect(alert).toHaveTextContent(message || i18n.t("common.failed"));
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    fireEvent.click(popover.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("keeps restore and delete failures on their own surfaces", async () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.DELETED,
    });
    mocks.restoreProject.mockRejectedValueOnce(new Error("Restore failed"));
    mocks.deleteProject.mockRejectedValueOnce(new Error("Delete failed"));
    render(<ProjectSettingsPage />);
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    const restoreAlert = await screen.findByRole("alert");
    expect(mocks.restoreProject).toHaveBeenCalledWith(mocks.project);
    expect(restoreAlert).toHaveTextContent("Restore failed");
    expect(restoreAlert).toHaveClass("border-error/40", "bg-error/10");
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    const dialog = within(await screen.findByRole("alertdialog"));
    expect(dialog.queryByRole("alert")).toBeNull();
    expect(dialog.getByRole("button", { name: "Delete" }).parentElement).toHaveClass("mt-6");
    fireEvent.click(dialog.getByRole("button", { name: "Delete" }));
    const deleteAlert = await dialog.findByRole("alert");
    expect(deleteAlert).toHaveTextContent("Delete failed");
    expect(deleteAlert).toHaveClass("border-error/40", "bg-error/10", "mt-4");
    expect(deleteAlert.nextElementSibling).toHaveClass("mt-4");
    fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test.each([
    ["en-US", "Archive Project"],
    ["es-ES", "Archivar Proyecto"],
    ["ja-JP", "プロジェクト をアーカイブ"],
    ["vi-VN", "Lưu trữ Dự án"],
    ["zh-CN", "归档项目"],
  ])("interpolates the archive confirmation title in %s", async (locale, title) => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    const translations = i18n.cloneInstance({ lng: locale, initAsync: false });
    render(
      <I18nextProvider i18n={translations}>
        <ProjectSettingsPage />
      </I18nextProvider>
    );

    fireEvent.click(
      screen.getByRole("button", { name: translations.t("common.archive") })
    );

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveAccessibleName(title);
    expect(dialog).toHaveAccessibleDescription(
      translations.t("project.settings.confirm-archive-project", {
        name: "Sample project",
      })
    );
    expect(dialog).not.toHaveTextContent("{{");
    expect(mocks.archiveProject).not.toHaveBeenCalled();
  });
});
