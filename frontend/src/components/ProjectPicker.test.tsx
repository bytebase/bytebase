import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { type Project, ProjectSchema, type SearchProjectsRequest } from "@/types/proto-es/v1/project_service_pb";
import { storageKeyRecentProjects } from "@/utils/storage-keys";

const mocks = vi.hoisted(() => ({
  searchProjects: vi.fn(),
  storeSearchProjects: vi.fn(),
  searchRecentProjects: vi.fn(),
  getProject: vi.fn(),
  select: vi.fn(),
  user: { name: "users/member", email: "member@example.com", workspace: "workspaces/one" },
  workspace: "workspaces/one",
  defaultProject: "projects/default",
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/api", () => ({
  projectServiceClientConnect: {
    // The Recent and All tabs call the same method; only Recent asks for IDs.
    searchProjects: (request: SearchProjectsRequest, options: unknown) =>
      request.filter.startsWith("resource_id in ")
        ? mocks.searchRecentProjects(request, options)
        : mocks.searchProjects(request, options),
    getProject: mocks.getProject,
  },
}));
vi.mock("@/hooks/useSessionPageSize", async () => {
  const { useState } = await import("react");
  return { getPageSizeOptions: () => [50, 100], useSessionPageSize: () => useState(50) };
});
vi.mock("@/stores/app/utils", () => ({ MAX_RECENT_PROJECT: 5 }));
vi.mock("@/components/ProjectLabel", () => ({ ProjectLabel: () => null }));
vi.mock("@/components/ui/ellipsis-text", () => ({
  EllipsisText: ({ children, text }: { children?: React.ReactNode; text?: string }) => <span>{text ?? children}</span>,
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    currentUser: mocks.user,
    serverInfo: { workspace: mocks.workspace, defaultProject: mocks.defaultProject },
    isSaaSMode: () => true,
    searchProjects: mocks.storeSearchProjects,
  });
  return { useAppStore: Object.assign((selector: (value: ReturnType<typeof state>) => unknown) => selector(state()), { getState: state }) };
});

import { ProjectPicker } from "./ProjectPicker";

const project = (id: string, title = id) => create(ProjectSchema, { name: `projects/${id}`, title, state: State.ACTIVE });
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail; });
  return { promise, resolve, reject };
};
const recentNames = (names: string[]) => localStorage.setItem(storageKeyRecentProjects("workspaces/one", "member@example.com"), JSON.stringify(names));
const view = () => <ProjectPicker onSelectProject={mocks.select} />;

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  mocks.user = { name: "users/member", email: "member@example.com", workspace: "workspaces/one" };
  mocks.workspace = "workspaces/one";
  mocks.defaultProject = "projects/default";
  mocks.searchProjects.mockResolvedValue({ projects: [], nextPageToken: "" });
  mocks.storeSearchProjects.mockResolvedValue({ projects: [], nextPageToken: "" });
  mocks.searchRecentProjects.mockResolvedValue({ projects: [] });
  mocks.getProject.mockResolvedValue(undefined);
});

describe("ProjectPicker", () => {
  test("shows recents once in visit order followed by the remaining projects", async () => {
    const orders = project("orders", "Orders");
    const sales = project("sales", "Sales");
    recentNames([sales.name, orders.name]);
    mocks.searchRecentProjects.mockResolvedValue({projects:[orders,sales]});
    mocks.searchProjects.mockResolvedValue({projects:[project("abc","ABC"),orders,sales]});
    render(<ProjectPicker navigation currentProjectName={sales.name} onSelectProject={mocks.select} />);
    const group = screen.getByRole("group",{name:"common.all-projects"});
    await waitFor(() => expect(within(group).getAllByRole("button").map(el=>el.textContent)).toEqual(["Sales","Orders","ABC"]));
    expect(screen.queryByRole("radiogroup")).toBeNull();
    const input = screen.getByRole("textbox");
    const first = screen.getByRole("button",{name:"Sales",current:true});
    fireEvent.keyDown(input,{key:"ArrowDown"});
    expect(first).toHaveFocus();
    fireEvent.keyDown(first,{key:"ArrowUp"});
    expect(input).toHaveFocus();
    fireEvent.keyDown(input,{key:"Enter"});
    expect(mocks.select).toHaveBeenCalledWith(sales,expect.anything());
    fireEvent.keyDown(input,{key:"Enter",metaKey:true});
    expect(mocks.select).toHaveBeenLastCalledWith(sales,expect.objectContaining({metaKey:true}));
  });

  test("shows IDs for duplicates and ID-only matches, and searches beyond recents", async () => {
    const items = [project("tax-1","Finance"),project("tax-2","Finance")];
    mocks.searchProjects.mockResolvedValueOnce({projects:items}).mockResolvedValue({projects:[project("tax-3","Shipping")]});
    render(<ProjectPicker navigation onSelectProject={mocks.select} />);
    expect(await screen.findByText("tax-1")).toBeVisible();
    expect(screen.getByText("tax-2")).toBeVisible();
    fireEvent.change(screen.getByRole("textbox"), {target:{value:"tax-3"}});
    const result = await screen.findByRole("button",{name:"Shipping"});
    expect(result).toHaveTextContent("tax-3");
    fireEvent.click(result, {metaKey:true});
    expect(mocks.select).toHaveBeenCalledWith(expect.objectContaining({name:"projects/tax-3"}),expect.objectContaining({metaKey:true}));
  });

  test("keeps verified recents selectable when the first directory page fails", async () => {
    const orders = project("orders", "Orders");
    recentNames([orders.name]);
    mocks.searchRecentProjects.mockResolvedValue({projects:[orders]});
    mocks.searchProjects.mockRejectedValueOnce(new ConnectError("unavailable", Code.Unavailable));
    render(<ProjectPicker navigation onSelectProject={mocks.select} />);
    await screen.findByRole("button", { name: "common.retry" });
    expect(screen.getByText("project.picker.recent-only")).toBeVisible();
    expect(within(screen.getByRole("group",{name:"common.all-projects"})).queryByRole("button",{name:"common.retry"})).toBeNull();
    fireEvent.click(screen.getByRole("button",{name:"Orders"}));
    expect(mocks.select).toHaveBeenCalledWith(orders,expect.anything());
  });

  test("navigation retries a failed next page without losing the loaded rows", async () => {
    mocks.searchProjects
      .mockResolvedValueOnce({ projects: [project("one", "First")], nextPageToken: "more" })
      .mockRejectedValueOnce(new ConnectError("unavailable", Code.Unavailable))
      .mockResolvedValueOnce({ projects: [project("two", "Second")] });
    render(<ProjectPicker navigation onSelectProject={mocks.select} />);
    const more = await screen.findByRole("button", { name: "common.load-more" });
    expect(screen.queryByRole("radiogroup")).toBeNull();
    expect(screen.getByRole("group", {name:"common.all-projects"})).toBeVisible();
    fireEvent.click(more);
    const retry = await screen.findByRole("button", { name: "common.retry" });
    expect(screen.getByRole("button", { name: "First" })).toBeVisible();
    fireEvent.click(retry);
    expect(await screen.findByRole("button", { name: "Second" })).toBeVisible();
    expect(screen.getByRole("button", { name: "First" })).toBeVisible();
    expect(mocks.searchProjects.mock.calls.map(([request]) => request.pageToken)).toEqual([
      "",
      "more",
      "more",
    ]);
  });

  test.each([true, false])("serializes the read-only search request with exclusion=%s without using the cache mutator", async (excludeDefaultProject) => {
    render(<ProjectPicker onSelectProject={mocks.select} excludeDefaultProject={excludeDefaultProject} />);
    await screen.findByText("project.picker.no-projects");
    expect(mocks.searchProjects).toHaveBeenCalledWith(expect.objectContaining({
      filter: excludeDefaultProject ? "exclude_default == true" : "",
      pageSize: 50,
      pageToken: "",
      orderBy: "title",
      showDeleted: false,
    }), expect.anything());
    expect(mocks.storeSearchProjects).not.toHaveBeenCalled();
  });

  test("escapes a quoted search query in the serialized RPC filter", async () => {
    render(view());
    await screen.findByText("project.picker.no-projects");
    fireEvent.change(screen.getByRole("textbox", { name: "common.search" }), { target: { value: '  Orders "Team"  ' } });
    await screen.findByText("project.picker.no-matches");
    expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ filter: '(name.contains("orders \\"team\\"") || resource_id.contains("orders \\"team\\"")) && exclude_default == true' }), expect.anything());
  });

  test("waits for fresh usable recents before defaulting to Recent", async () => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise);
    render(view());
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    await act(async () => pending.resolve({ projects: [project("orders", "Orders")] }));
    expect(screen.getByRole("tab", { name: "common.recent" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("button", { name: "Orders" })).toBeVisible();
  });

  test("does not replace an explicit All choice when recents finish loading", async () => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise);
    mocks.searchProjects.mockResolvedValue({ projects: [project("billing", "Billing")] });
    render(view());
    await screen.findByRole("button", { name: "Billing" });
    fireEvent.click(screen.getByRole("tab", { name: "common.all" }));
    await act(async () => pending.resolve({ projects: [project("orders", "Orders")] }));
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("button", { name: "Billing" })).toBeVisible();
  });

  test("does not reset a search being typed before recents finish loading", async () => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise);
    render(view());
    fireEvent.input(screen.getByRole("textbox", { name: "common.search" }), { target: { value: "ord" } });
    await act(async () => pending.resolve({ projects: [project("orders", "Orders")] }));
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
  });

  test("bounds and validates stored names and ignores archived, default, denied, and unexpected recent rows", async () => {
    recentNames(["invalid", "projects/", "projects/-", "projects/default", "projects/orders", "projects/denied", "projects/archived", "projects/billing", "projects/support", "projects/overflow"]);
    mocks.searchRecentProjects.mockResolvedValue({
      projects: [project("support", "Support"), { ...project("archived"), state: State.DELETED }, project("unrequested", "Unexpected"), project("orders", "Orders")],
    });
    render(view());
    expect(await screen.findByRole("button", { name: "Orders" })).toBeVisible();
    expect(mocks.searchRecentProjects).toHaveBeenCalledOnce();
    expect(mocks.searchRecentProjects.mock.calls[0][0]).toMatchObject({
      filter: 'resource_id in ["orders", "denied", "archived", "billing", "support"]',
      pageSize: 5,
    });
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(within(screen.getByRole("tabpanel", { name: "common.recent" })).getAllByRole("button").map((button) => button.textContent)).toEqual(["Orders", "Support"]);
  });

  test("uses the server default name and stays on All when no usable recents remain", async () => {
    mocks.defaultProject = "projects/system";
    recentNames(["projects/system", "projects/archived"]);
    mocks.searchRecentProjects.mockResolvedValue({ projects: [{ ...project("archived"), state: State.DELETED }] });
    mocks.searchProjects.mockResolvedValue({ projects: [project("system", "System"), project("orders", "Orders"), { ...project("archived"), state: State.DELETED }, project("", "Invalid")] });
    render(view());
    expect(await screen.findByRole("button", { name: "Orders" })).toBeVisible();
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("button", { name: "System" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Invalid" })).toBeNull();
    fireEvent.click(screen.getByRole("tab", { name: "common.recent" }));
    expect(await screen.findByText("project.picker.no-recent-projects")).toBeVisible();
  });

  test("falls back to All for searches without recent matches and preserves input whitespace", async () => {
    recentNames(["projects/orders"]);
    mocks.searchRecentProjects.mockResolvedValue({ projects: [project("orders", "Orders")] });
    mocks.searchProjects.mockImplementation(async ({ filter }: { filter: string }) => ({ projects: filter.includes('"billing team"') ? [project("billing", "Billing Team")] : [] }));
    render(view());
    await screen.findByRole("button", { name: "Orders" });
    const search = screen.getByRole("textbox", { name: "common.search" });
    fireEvent.change(search, { target: { value: "billing team " } });
    expect(await screen.findByRole("button", { name: "Billing Team" })).toBeVisible();
    expect(search).toHaveValue("billing team ");
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ filter: '(name.contains("billing team") || resource_id.contains("billing team")) && exclude_default == true', pageSize: 50, pageToken: "" }), expect.anything());
  });

  test("keeps an explicit All choice after clearing a search that temporarily fell back from Recent", async () => {
    recentNames(["projects/orders"]);
    mocks.searchRecentProjects.mockResolvedValue({ projects: [project("orders", "Orders")] });
    mocks.searchProjects.mockResolvedValue({ projects: [project("billing", "Billing")] });
    render(view());
    await screen.findByRole("button", { name: "Orders" });
    const search = screen.getByRole("textbox", { name: "common.search" });
    fireEvent.change(search, { target: { value: "billing" } });
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    fireEvent.click(screen.getByRole("tab", { name: "common.all" }));
    const refreshed = deferred<{ projects: Project[] }>();
    mocks.searchProjects.mockReturnValueOnce(refreshed.promise);
    fireEvent.change(search, { target: { value: "" } });
    await waitFor(() => expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ filter: "exclude_default == true" }), expect.anything()));
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tabpanel", { name: "common.all" })).toHaveTextContent("common.loading");
    await act(async () => refreshed.resolve({ projects: [project("billing", "Billing")] }));
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
  });

  test("shows recent failures with retry while keeping All usable", async () => {
    recentNames(["projects/orders"]);
    mocks.searchRecentProjects.mockRejectedValueOnce(new ConnectError("unavailable", Code.Unavailable)).mockResolvedValueOnce({ projects: [project("orders", "Orders")] });
    mocks.searchProjects.mockResolvedValue({ projects: [project("billing", "Billing")] });
    render(view());
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("project.picker.recent-error");
    const retry = within(alert).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry.lastElementChild).toHaveClass(
      "lucide-refresh-cw", "size-3.5", "shrink-0"
    );
    expect(screen.getByRole("button", { name: "Billing" })).toBeVisible();
    fireEvent.click(within(alert).getByRole("button", { name: "common.retry" }));
    expect(await screen.findByRole("button", { name: "Orders" })).toBeVisible();
  });

  test("preserves an empty filtered page's continuation before claiming an empty directory", async () => {
    mocks.searchProjects.mockResolvedValueOnce({ projects: [], nextPageToken: "accessible-page" }).mockResolvedValueOnce({ projects: [project("orders", "Orders")] });
    render(view());
    const more = await screen.findByRole("button", { name: "common.load-more" });
    expect(screen.queryByText("project.picker.no-projects")).toBeNull();
    fireEvent.click(more);
    expect(await screen.findByRole("button", { name: "Orders" })).toBeVisible();
    expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ pageToken: "accessible-page" }), expect.anything());
  });

  test("retries the failed continuation and deduplicates rows without losing prior pages", async () => {
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    const orders = project("orders", "Orders");
    mocks.searchProjects.mockResolvedValueOnce({ projects: [orders], nextPageToken: "page-two" }).mockRejectedValueOnce(new Error("unavailable")).mockResolvedValueOnce({ projects: [orders, project("billing", "Billing")] });
    render(view());
    await screen.findByRole("button", { name: "Orders" });
    fireEvent.click(screen.getByRole("button", { name: "common.load-more" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("project.picker.load-error");
    const retry = within(alert).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(screen.getByRole("button", { name: "Orders" })).toBeVisible();
    fireEvent.click(within(alert).getByRole("button", { name: "common.retry" }));
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    expect(screen.getAllByRole("button", { name: "Orders" })).toHaveLength(1);
    expect(mocks.searchProjects.mock.calls.map(([request]) => request.pageToken)).toEqual(["", "page-two", "page-two"]);
    error.mockRestore();
  });

  test("distinguishes an initial failure, no projects, and no search matches", async () => {
    const error = vi.spyOn(console, "error").mockImplementation(() => {});
    mocks.searchProjects.mockRejectedValueOnce(new Error("unavailable"));
    render(view());
    const alert = await screen.findByRole("alert");
    expect(screen.queryByText("project.picker.no-projects")).toBeNull();
    fireEvent.click(within(alert).getByRole("button", { name: "common.retry" }));
    expect(await screen.findByText("project.picker.no-projects")).toBeVisible();
    fireEvent.change(screen.getByRole("textbox", { name: "common.search" }), { target: { value: "missing" } });
    expect(await screen.findByText("project.picker.no-matches")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "common.clear" }));
    expect(screen.getByRole("textbox", { name: "common.search" })).toHaveValue("");
    expect(await screen.findByText("project.picker.no-projects")).toBeVisible();
    error.mockRestore();
  });

  test("resets page-size requests and discards old page responses", async () => {
    const pending = deferred<{ projects: Project[]; nextPageToken: string }>();
    mocks.searchProjects.mockReturnValueOnce(pending.promise).mockResolvedValue({ projects: [project("current", "Current")] });
    render(view());
    fireEvent.click(screen.getByRole("combobox"));
    const option = await screen.findByRole("option", { name: "100" });
    fireEvent.keyDown(option, { key: "Enter" });
    fireEvent.keyUp(option, { key: "Enter" });
    expect(await screen.findByRole("button", { name: "Current" })).toBeVisible();
    await act(async () => pending.resolve({ projects: [project("stale", "Stale")], nextPageToken: "old-page" }));
    expect(screen.queryByRole("button", { name: "Stale" })).toBeNull();
    expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ pageSize: 100, pageToken: "" }), expect.anything());
  });

  test("discards old search results and resets the page cursor", async () => {
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchProjects.mockResolvedValueOnce({ projects: [project("orders", "Orders")], nextPageToken: "old-page" }).mockReturnValueOnce(pending.promise).mockResolvedValue({ projects: [project("billing", "Billing")] });
    render(view());
    await screen.findByRole("button", { name: "Orders" });
    fireEvent.click(screen.getByRole("button", { name: "common.load-more" }));
    fireEvent.change(screen.getByRole("textbox", { name: "common.search" }), { target: { value: "billing" } });
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    await act(async () => pending.resolve({ projects: [project("stale", "Stale")] }));
    expect(screen.queryByRole("button", { name: "Stale" })).toBeNull();
    expect(mocks.searchProjects).toHaveBeenLastCalledWith(expect.objectContaining({ filter: '(name.contains("billing") || resource_id.contains("billing")) && exclude_default == true', pageToken: "" }), expect.anything());
  });

  test.each(["user", "workspace", "defaultProject"] as const)("rejects stale results and row events after changing %s", async (field) => {
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchProjects.mockResolvedValueOnce({ projects: [project("orders", "Orders")] }).mockReturnValueOnce(pending.promise).mockResolvedValue({ projects: [project("billing", "Billing")] });
    const rendered = render(view());
    const row = await screen.findByRole("button", { name: "Orders" });
    fireEvent.change(screen.getByRole("textbox", { name: "common.search" }), { target: { value: "waiting" } });
    await waitFor(() => expect(mocks.searchProjects).toHaveBeenCalledTimes(2));
    if (field === "user") mocks.user = { ...mocks.user, name: "users/other", email: "other@example.com" };
    else if (field === "workspace") mocks.workspace = "workspaces/two";
    else mocks.defaultProject = "projects/changed-default";
    fireEvent.click(row, { metaKey: true });
    expect(mocks.select).not.toHaveBeenCalled();
    rendered.rerender(view());
    expect(screen.getByRole("textbox", { name: "common.search" })).toHaveValue("");
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    await act(async () => pending.resolve({ projects: [project("stale", "Stale")] }));
    expect(screen.queryByRole("button", { name: "Stale" })).toBeNull();
  });

  test("passes the original modified event and marks the current project", async () => {
    const orders = project("orders", "Orders");
    mocks.searchProjects.mockResolvedValue({ projects: [orders] });
    render(<ProjectPicker currentProjectName={orders.name} onSelectProject={mocks.select} toolbarActions={<button type="button">Create</button>} />);
    const button = await screen.findByRole("button", { name: "Orders" });
    fireEvent.click(button, { metaKey: true });
    expect(mocks.select).toHaveBeenCalledWith(orders, expect.objectContaining({ metaKey: true, target: button }));
    expect(button.closest("tr")).toHaveAttribute("aria-current", "true");
    expect(screen.getByRole("button", { name: "Create" })).toBeVisible();
  });

  test("rejects a visible row's action immediately when the live actor changes before rerender", async () => {
    mocks.searchProjects.mockResolvedValue({ projects: [project("orders", "Orders")] });
    render(view());
    const button = await screen.findByRole("button", { name: "Orders" });
    mocks.user = { ...mocks.user, name: "users/other" };
    fireEvent.click(button, { metaKey: true });
    expect(mocks.select).not.toHaveBeenCalled();
  });

  test("reloads scoped recent names and discards the previous workspace's delayed batch", async () => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise).mockResolvedValueOnce({ projects: [project("billing", "Billing")] });
    const rendered = render(view());
    mocks.user = { ...mocks.user, workspace: "workspaces/two" };
    mocks.workspace = "workspaces/two";
    localStorage.setItem(storageKeyRecentProjects("workspaces/two", "member@example.com"), JSON.stringify(["projects/billing"]));
    rendered.rerender(view());
    expect(await screen.findByRole("button", { name: "Billing" })).toBeVisible();
    await act(async () => pending.resolve({ projects: [project("orders", "Orders")] }));
    expect(screen.queryByRole("button", { name: "Orders" })).toBeNull();
    expect(mocks.searchRecentProjects.mock.calls.map(([request]) => request.filter)).toEqual(['resource_id in ["orders"]', 'resource_id in ["billing"]']);
  });

  test("cancels the recent request after unmount", async () => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise);
    const rendered = render(view());
    const signal = mocks.searchRecentProjects.mock.calls[0][1].signal as AbortSignal;
    rendered.unmount();
    expect(signal.aborted).toBe(true);
  });

  test.each([
    ["answer", (pending: ReturnType<typeof deferred<{ projects: Project[] }>>) => pending.resolve({ projects: [project("orders", "Orders")] })],
    ["failure", (pending: ReturnType<typeof deferred<{ projects: Project[] }>>) => pending.reject(new ConnectError("unavailable", Code.Unavailable))],
  ])("ignores a recent %s after the live actor changes before rerender", async (_, settle) => {
    recentNames(["projects/orders"]);
    const pending = deferred<{ projects: Project[] }>();
    mocks.searchRecentProjects.mockReturnValueOnce(pending.promise);
    render(view());
    await screen.findByText("project.picker.no-projects");
    mocks.user = { ...mocks.user, name: "users/other" };
    await act(async () => settle(pending));
    expect(screen.getByRole("tab", { name: "common.all" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("can include the server default project when requested", async () => {
    mocks.defaultProject = "projects/system";
    recentNames(["projects/system"]);
    mocks.searchRecentProjects.mockResolvedValue({ projects: [project("system", "System")] });
    render(<ProjectPicker onSelectProject={mocks.select} excludeDefaultProject={false} />);
    expect(await screen.findByRole("button", { name: "System" })).toBeVisible();
    expect(mocks.searchRecentProjects.mock.calls[0][0].filter).toBe('resource_id in ["system"]');
    expect(mocks.searchProjects).toHaveBeenCalledWith(expect.objectContaining({ filter: "" }), expect.anything());
  });

  test("refreshes recent history when entering Recent after a modified selection leaves the picker mounted", async () => {
    const orders = project("orders", "Orders");
    mocks.searchProjects.mockResolvedValue({ projects: [orders] });
    mocks.searchRecentProjects.mockResolvedValue({ projects: [orders] });
    render(<ProjectPicker onSelectProject={(selected, event) => {
      mocks.select(selected, event);
      recentNames([selected.name]);
    }} />);
    fireEvent.click(await screen.findByRole("button", { name: "Orders" }), { metaKey: true });
    const recent = screen.getByRole("tab", { name: "common.recent" });
    act(() => recent.focus());
    fireEvent.click(recent, { detail: 0 });
    expect(await within(await screen.findByRole("tabpanel", { name: "common.recent" })).findByRole("button", { name: "Orders" })).toBeVisible();
    expect(mocks.searchRecentProjects).toHaveBeenCalledTimes(1);
    expect(mocks.select).toHaveBeenCalledWith(orders, expect.objectContaining({ metaKey: true }));
  });

  test("keeps arrow navigation manual and refreshes Recent on keyboard-generated activation", async () => {
    const orders = project("orders", "Orders");
    mocks.searchProjects.mockResolvedValue({ projects: [orders] });
    mocks.searchRecentProjects.mockResolvedValue({ projects: [orders] });
    render(view());
    await screen.findByRole("button", { name: "Orders" });
    recentNames([orders.name]);
    const all = screen.getByRole("tab", { name: "common.all" });
    act(() => all.focus());
    fireEvent.keyDown(all, { key: "ArrowLeft" });
    const recent = screen.getByRole("tab", { name: "common.recent" });
    await waitFor(() => expect(document.activeElement).toBe(recent));
    expect(all).toHaveAttribute("aria-selected", "true");
    fireEvent.click(recent, { detail: 0 });
    expect(await within(await screen.findByRole("tabpanel", { name: "common.recent" })).findByRole("button", { name: "Orders" })).toBeVisible();
    expect(mocks.searchRecentProjects).toHaveBeenCalledTimes(1);
  });
});
