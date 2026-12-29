import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { EnvironmentSetting_EnvironmentSchema } from "@/types/proto-es/v1/setting_service_pb";
import { EnvironmentsPage } from "./EnvironmentsPage";

const mocks = vi.hoisted(() => ({
  notify: vi.fn(),
  replace: vi.fn(),
  beforeEach: vi.fn((_guard: (...args: any[]) => void) => () => {}),
}));
vi.mock("@/app/router", () => ({ router: {
  currentRoute: { value: {} },
  replace: mocks.replace,
  beforeEach: mocks.beforeEach,
} }));
vi.mock("@/stores", async (importOriginal) => ({
  ...await importOriginal<typeof import("@/stores")>(),
  pushNotification: mocks.notify,
}));
vi.mock("@/utils/featureGates", async (importOriginal) => ({
  ...await importOriginal<typeof import("@/utils/featureGates")>(),
  sqlReviewV2Enabled: () => true,
}));
vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string, options?: { name?: string }) =>
    key === "common.reorder-target" ? `Reorder ${options?.name}` : key }),
}));

const makeEnv = (id: string, title: string, order: number) => ({
  ...create(EnvironmentSetting_EnvironmentSchema, { id, name: `environments/${id}`, title }),
  color: "#4f46e5",
  order,
});
const development = makeEnv("development", "Development", 0);
const staging = makeEnv("staging", "Staging", 1);
const defaults = useAppStore.getInitialState();
const emptyInstances = { instances: [], nextPageToken: "" };
const emptyDatabases = { databases: [], nextPageToken: "" };
const fetchInstances = vi.fn(async () => emptyInstances);
const fetchDatabases = vi.fn(async () => emptyDatabases);
const deleteEnvironment = vi.fn(async () => {
  useAppStore.setState({ environmentList: [staging] });
});
const refreshEnvironmentList = vi.fn(async () => [staging]);

beforeEach(() => {
  vi.clearAllMocks();
  window.history.replaceState({}, "", "/settings/environments");
  useAppStore.setState({
    ...defaults,
    environmentList: [development, staging],
    fetchEnvironments: async () => undefined,
    getOrFetchPolicyByParentAndType: async () => undefined,
    loadSubscription: async () => undefined,
    workspaceResourceName: () => "workspaces/example",
    hasWorkspacePermission: () => true,
    hasInstanceFeature: () => true,
    fetchInstanceList: fetchInstances,
    fetchDatabases,
    deleteEnvironment,
    refreshEnvironmentList,
  }, true);
});

afterEach(() => {
  cleanup();
  useAppStore.setState(defaults, true);
});

const openDelete = () => {
  fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
  const dialog = screen.getByRole("dialog");
  return { dialog, confirm: within(dialog).getByRole("button", { name: "common.delete" }) };
};

const acknowledgeConsequences = async (dialog: HTMLElement) => {
  fireEvent.click(await within(dialog).findByRole("checkbox"));
};

test("always requires impact acknowledgment without a non-authoritative dependency lookup", async () => {
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  expect(confirm).toBeDisabled();
  fireEvent.click(confirm);
  expect(deleteEnvironment).not.toHaveBeenCalled();
  const acknowledgment = await within(dialog).findByRole("checkbox");
  expect(acknowledgment).not.toBeChecked();
  expect(within(dialog).getByText("environment.delete-description")).toBeVisible();
  fireEvent.click(acknowledgment);
  expect(confirm).toBeEnabled();
  expect(deleteEnvironment).not.toHaveBeenCalled();
  expect(fetchInstances).not.toHaveBeenCalled();
  expect(fetchDatabases).not.toHaveBeenCalled();
});

test("names each reorder handle with its environment", async () => {
  render(<EnvironmentsPage />);
  fireEvent.click(screen.getByRole("button", { name: "common.reorder" }));
  for (const env of [development, staging]) {
    expect(await screen.findByRole("button", { name: `Reorder ${env.title}` })).toBeVisible();
  }
});

test("holds a failed environment deletion open for explicit retry and locks it while pending", async () => {
  let rejectWrite!: (error: Error) => void;
  deleteEnvironment.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectWrite = reject; }));
  render(<EnvironmentsPage />);
  const create = screen.getByRole("button", { name: "common.create" });
  const reorder = screen.getByRole("button", { name: "common.reorder" });
  const guard = mocks.beforeEach.mock.calls[0][0];
  const next = vi.fn();
  const reset = vi.fn();
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  expect(dialog).toBeVisible();
  expect(confirm).toBeDisabled();
  expect(within(dialog).getByRole("button", { name: "common.cancel" })).toBeDisabled();
  expect(create).toBeDisabled();
  expect(reorder).toBeDisabled();
  guard({}, {}, next, { reset });
  expect(next).toHaveBeenCalledExactlyOnceWith(false);
  expect(reset).toHaveBeenCalledTimes(1);
  const unload = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(unload);
  expect(unload.defaultPrevented).toBe(true);
  fireEvent.keyDown(dialog, { key: "Escape" });
  fireEvent.click(confirm);
  expect(deleteEnvironment).toHaveBeenCalledExactlyOnceWith("environments/development");
  await act(async () => rejectWrite(new ConnectError("cannot delete", Code.FailedPrecondition)));
  expect(within(dialog).getByRole("alert")).toHaveTextContent("cannot delete");
  expect(within(dialog).getByRole("alert")).toHaveClass("mt-4");
  expect(confirm).toBeEnabled();
  expect(create).toBeEnabled();
  expect(reorder).toBeEnabled();
  next.mockClear();
  guard({}, {}, next);
  expect(next).toHaveBeenCalledExactlyOnceWith();
  expect(mocks.notify).not.toHaveBeenCalled();
  fireEvent.click(confirm);
  await screen.findByRole("tabpanel", { name: /Staging/ });
  expect(deleteEnvironment).toHaveBeenCalledTimes(2);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole("tab", { name: /Staging/ })).toHaveFocus());
});

test("does not refresh or replay an acknowledged delete after the store updates its environment cache", async () => {
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  await screen.findByRole("tabpanel", { name: /Staging/ });
  expect(refreshEnvironmentList).not.toHaveBeenCalled();
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
});

test("requires fresh acknowledgment after closing a review and selecting another environment", async () => {
  render(<EnvironmentsPage />);
  const first = openDelete();
  await acknowledgeConsequences(first.dialog);
  expect(first.confirm).toBeEnabled();
  fireEvent.click(within(first.dialog).getByRole("button", { name: "common.cancel" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  fireEvent.click(screen.getByRole("tab", { name: /Staging/ }));
  const second = openDelete();
  expect(second.dialog).toHaveAccessibleName("common.delete 'Staging'?");
  expect(second.confirm).toBeDisabled();
  expect(within(second.dialog).getByRole("checkbox")).not.toBeChecked();
  await acknowledgeConsequences(second.dialog);
  expect(second.confirm).toBeEnabled();
  expect(deleteEnvironment).not.toHaveBeenCalled();
});

test("requires a page reload after an ambiguous delete without readback or blind retry", async () => {
  deleteEnvironment.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  await screen.findAllByText("common.action-outcome-unknown");
  expect(confirm).toBeDisabled();
  expect(within(dialog).queryByRole("button", { name: "common.refresh" })).not.toBeInTheDocument();
  fireEvent.click(confirm);
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
  expect(refreshEnvironmentList).not.toHaveBeenCalled();
});

test("keeps a page-local reload requirement after closing an ambiguous delete", async () => {
  deleteEnvironment.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  await screen.findAllByText("common.action-outcome-unknown");
  expect(within(dialog).getByRole("alert")).toHaveClass("border-warning/40", "bg-warning/10", "text-sm", "mt-4");
  expect(dialog).toHaveAccessibleDescription("common.action-outcome-unknown");
  fireEvent.click(within(dialog).getByRole("button", { name: "common.cancel" }));
  const warning = screen.getByText("common.action-outcome-unknown").closest('[role="alert"]');
  expect(warning).toHaveClass("bg-warning/10", "text-main");
  expect(screen.getByRole("button", { name: "common.create" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "common.reorder" })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "common.refresh" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "common.delete" })).not.toBeInTheDocument();
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
  expect(refreshEnvironmentList).not.toHaveBeenCalled();
});
