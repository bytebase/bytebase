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
}));
vi.mock("@/app/router", () => ({ router: {
  currentRoute: { value: {} },
  replace: mocks.replace,
  beforeEach: () => () => {},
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
  useTranslation: () => ({ t: (key: string) => key }),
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

test("requires a successful, current dependency check before permitting the delete", async () => {
  let rejectCheck!: (error: Error) => void;
  fetchInstances.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectCheck = reject; }));
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  expect(confirm).toBeDisabled();
  fireEvent.click(confirm);
  expect(deleteEnvironment).not.toHaveBeenCalled();
  await act(async () => rejectCheck(new Error("unavailable")));
  expect(within(dialog).getByRole("alert")).toHaveTextContent("environment.delete-check-failed");
  expect(confirm).toBeDisabled();
  useAppStore.setState({ fetchInstanceList: async () => ({ instances: [{} as never], nextPageToken: "" }) });
  fireEvent.click(within(dialog).getByRole("button", { name: "common.retry" }));
  const acknowledgment = await within(dialog).findByRole("checkbox");
  expect(confirm).toBeDisabled();
  fireEvent.click(acknowledgment);
  expect(confirm).toBeEnabled();
  expect(deleteEnvironment).not.toHaveBeenCalled();
});

test("holds a failed environment deletion open for explicit retry and locks it while pending", async () => {
  let rejectWrite!: (error: Error) => void;
  deleteEnvironment.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectWrite = reject; }));
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  expect(dialog).toBeVisible();
  expect(confirm).toBeDisabled();
  expect(within(dialog).getByRole("button", { name: "common.cancel" })).toBeDisabled();
  fireEvent.keyDown(dialog, { key: "Escape" });
  fireEvent.click(confirm);
  expect(deleteEnvironment).toHaveBeenCalledExactlyOnceWith("environments/development");
  await act(async () => rejectWrite(new ConnectError("cannot delete", Code.FailedPrecondition)));
  expect(within(dialog).getByRole("alert")).toHaveTextContent("common.failed");
  expect(confirm).toBeEnabled();
  expect(mocks.notify).not.toHaveBeenCalled();
  fireEvent.click(confirm);
  await screen.findByRole("tabpanel", { name: /Staging/ });
  expect(deleteEnvironment).toHaveBeenCalledTimes(2);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

test("recovers from a post-delete refresh failure without submitting another delete", async () => {
  refreshEnvironmentList.mockResolvedValueOnce([]);
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  expect(await screen.findByText("environment.delete-refresh-failed")).toBeInTheDocument();
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  fireEvent.click(screen.getByRole("button", { name: "common.refresh" }));
  await screen.findByRole("tabpanel", { name: /Staging/ });
  await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  expect(refreshEnvironmentList).toHaveBeenCalledTimes(2);
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
});

test("does not let an old environment's resource lookup authorize the current review", async () => {
  let resolveOld!: (value: typeof emptyDatabases) => void;
  let resolveCurrent!: (value: typeof emptyDatabases) => void;
  fetchDatabases.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve; }));
  fetchDatabases.mockImplementationOnce(() => new Promise((resolve) => { resolveCurrent = resolve; }));
  render(<EnvironmentsPage />);
  const first = openDelete();
  fireEvent.click(within(first.dialog).getByRole("button", { name: "common.cancel" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  fireEvent.click(screen.getByRole("tab", { name: /Staging/ }));
  const second = openDelete();
  await act(async () => resolveOld(emptyDatabases));
  expect(second.dialog).toHaveAccessibleName("common.delete 'Staging'?");
  expect(second.confirm).toBeDisabled();
  await act(async () => resolveCurrent(emptyDatabases));
  expect(second.confirm).toBeDisabled();
  await acknowledgeConsequences(second.dialog);
  expect(second.confirm).toBeEnabled();
  expect(fetchDatabases.mock.calls).toEqual([
    [expect.objectContaining({ filter: { environment: development.name } })],
    [expect.objectContaining({ filter: { environment: staging.name } })],
  ]);
});

test("checks an unknown delete outcome without replaying the write after a failed read", async () => {
  deleteEnvironment.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  refreshEnvironmentList.mockResolvedValueOnce([]);
  refreshEnvironmentList.mockImplementationOnce(async () => {
    useAppStore.setState({ environmentList: [staging] });
    return [staging];
  });
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  await within(dialog).findByText("environment.delete-status-unknown");
  expect(within(dialog).queryByRole("button", { name: "common.delete" })).not.toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole("button", { name: "common.refresh" }));
  await waitFor(() => expect(within(dialog).getByRole("button", { name: "common.refresh" })).toBeEnabled());
  expect(within(dialog).getByText("environment.delete-status-unknown")).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole("button", { name: "common.refresh" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
  expect(refreshEnvironmentList).toHaveBeenCalledTimes(2);
});

test("blocks sibling environment writes after closing an unresolved delete until an authoritative read", async () => {
  deleteEnvironment.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  refreshEnvironmentList.mockResolvedValueOnce([development, staging]);
  render(<EnvironmentsPage />);
  const { dialog, confirm } = openDelete();
  await acknowledgeConsequences(dialog);
  fireEvent.click(confirm);
  await within(dialog).findByText("environment.delete-status-unknown");
  fireEvent.click(within(dialog).getByRole("button", { name: "common.cancel" }));
  expect(screen.getByRole("button", { name: "common.create" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "common.reorder" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "common.refresh" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "common.create" })).toBeEnabled());
  expect(deleteEnvironment).toHaveBeenCalledTimes(1);
  expect(refreshEnvironmentList).toHaveBeenCalledTimes(1);
});
