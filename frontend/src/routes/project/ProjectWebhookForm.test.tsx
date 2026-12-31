import { create } from "@bufbuild/protobuf";
import { fireEvent } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { WebhookType } from "@/types/proto-es/v1/common_pb";
import {
  Activity_Type,
  ProjectSchema,
  WebhookSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { ProjectWebhookForm } from "./ProjectWebhookForm";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT =
  true;

const mocks = vi.hoisted(() => ({
  beforeEach: vi.fn((_guard: (to: unknown, from: unknown, next: (value?: boolean) => void) => void) => () => {}),
  push: vi.fn(),
  getOrFetchSettingByName: vi.fn(),
  permission: true,
  supportDirectMessage: false,
  confirmation: undefined as { open: boolean; onConfirm: () => Promise<unknown> } | undefined,
}));

vi.mock("@/components/ui/confirmation-popover", () => ({
  ConfirmationPopover: (props: NonNullable<typeof mocks.confirmation>) => { mocks.confirmation = props; return null; },
}));
vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: React.ReactNode }) => children,
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => children,
  DropdownMenuItem: ({ children, onClick }: { children: React.ReactNode; onClick: () => void }) => <button onClick={onClick}>{children}</button>,
  DropdownMenuTrigger: ({ children }: { children: React.ReactNode }) => <button>{children}</button>,
}));
vi.mock("@/utils", async (original) => ({
  ...(await original<typeof import("@/utils")>()),
  hasProjectPermissionV2: () => mocks.permission,
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", () => ({
  router: {
    beforeEach: mocks.beforeEach,
    push: mocks.push,
    resolve: vi.fn(() => ({ href: "#" })),
  },
}));

vi.mock("@/components/ExternalUrlAlert", () => ({
  ExternalUrlAlert: () => null,
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/types", () => ({
  projectWebhookV1TypeItemList: () => [
    {
      type: WebhookType.SLACK,
      name: "Slack",
      urlPlaceholder: "Webhook URL",
      supportDirectMessage: mocks.supportDirectMessage,
    },
  ],
  projectWebhookV1ActivityItemList: () => [
    {
      activity: Activity_Type.ISSUE_CREATED,
      title: "Issue creation",
      label: "When an issue is created",
      supportDirectMessage: false,
    },
  ],
}));

const store = {
  createProjectWebhook: vi.fn(),
  updateProjectWebhook: vi.fn(),
  deleteProjectWebhook: vi.fn(),
  testProjectWebhook: vi.fn(),
  settingsByName: new Map(),
  getSettingByName: vi.fn(),
  getOrFetchSettingByName: mocks.getOrFetchSettingByName,
  getProjectByName: (name: string) => create(ProjectSchema, { name }),
  updateProjectCache: vi.fn(),
};

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof store) => unknown) => selector(store),
    { getState: () => store }
  ),
}));

const rendered: Array<{
  container: HTMLDivElement;
  root: ReturnType<typeof createRoot>;
}> = [];

beforeEach(() => { mocks.permission = true; mocks.supportDirectMessage = false; });

afterEach(() => {
  for (const { container, root } of rendered.splice(0)) {
    act(() => root.unmount());
    container.remove();
  }
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

const renderForm = (createMode: boolean, allowEdit = true) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  rendered.push({ container, root });

  act(() => {
    root.render(
      <ProjectWebhookForm
        allowEdit={allowEdit}
        create={createMode}
        project={create(ProjectSchema, { name: "projects/p" })}
        webhook={create(WebhookSchema, {
          name: createMode ? "" : "projects/p/webhooks/w",
          title: "release channel",
          type: WebhookType.SLACK,
          notificationTypes: [Activity_Type.ISSUE_CREATED],
        })}
      />
    );
  });

  return container;
};

describe("ProjectWebhookForm", () => {
  test("does not offer tests or editing to read-only users", () => {
    const container = renderForm(false, false);
    expect(container).not.toHaveTextContent("project.webhook.test-webhook");
    expect(container).not.toHaveTextContent("common.update");
    expect(container.querySelector('[role="checkbox"]')).toHaveAttribute("aria-disabled", "true");
  });

  test("locks the submitted draft until the request settles", async () => {
    const container = renderForm(true);
    const url = container.querySelector('input[placeholder="Webhook URL"]')!;
    fireEvent.change(url, { target: { value: "https://example.com/hook" } });
    const request = Promise.withResolvers<never>();
    store.createProjectWebhook.mockReturnValueOnce(request.promise);
    const button = [...container.querySelectorAll("button")].find(
      (item) => item.textContent === "common.create"
    )!;
    fireEvent.click(button);
    expect(button).toBeDisabled();
    expect(url.closest("[inert]")).not.toBeNull();
    await act(async () => request.reject(new Error("Unavailable")));
    expect(url.closest("[inert]")).toBeNull();
    expect(button).toBeEnabled();
  });

  test("protects unsaved edits but clears the guard before navigating after create", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    const container = renderForm(true);
    const url = container.querySelector('input[placeholder="Webhook URL"]')!;
    const submit = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.create"
    )!;
    const next = vi.fn();
    const leave = () => mocks.beforeEach.mock.calls.at(-1)![0]({}, {}, next);
    fireEvent.change(url, { target: { value: "https://example.com/hook" } });
    expect(submit).toBeEnabled();
    store.createProjectWebhook.mockRejectedValueOnce(new Error("Failed"));
    await act(async () => submit.click());
    expect(store.createProjectWebhook).toHaveBeenCalledOnce();
    expect(store.createProjectWebhook).toHaveBeenCalledWith(
      "projects/p", expect.objectContaining({ url: "https://example.com/hook" }), { byCaller: true }
    );
    expect(container.querySelector('[role="alert"]')).toHaveTextContent("Failed");
    expect(url).toHaveValue("https://example.com/hook");
    expect(mocks.push).not.toHaveBeenCalled();
    leave();
    expect(next).toHaveBeenCalledWith(false);
    confirm.mockClear();
    next.mockClear();

    store.createProjectWebhook.mockResolvedValueOnce(create(ProjectSchema, { name: "projects/p" }));
    mocks.push.mockImplementationOnce(leave);
    await act(async () => submit.click());
    expect(next).toHaveBeenCalledWith();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(confirm).not.toHaveBeenCalled();
    expect(submit).toBeDisabled();
    fireEvent.change(url, { target: { value: "https://example.com/other" } });
    leave();
    expect(confirm).toHaveBeenCalledOnce();
  });

  test("keeps webhook test failures inline for the tested draft only", async () => {
    const container = renderForm(false);
    const testButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "project.webhook.test-webhook"
    )!;
    store.testProjectWebhook.mockResolvedValueOnce({ error: "Provider unavailable" });
    await act(async () => testButton.click());
    expect(store.testProjectWebhook).toHaveBeenCalledWith(
      expect.anything(), expect.objectContaining({ url: "" }), { byCaller: true }
    );
    expect(container.querySelector('[role="alert"]')).toHaveTextContent("Provider unavailable");
    const title = container.querySelector('input[value="release channel"]')!;
    fireEvent.change(title, { target: { value: "New channel" } });
    expect(container.querySelector('[role="alert"]')).toBeNull();
    const update = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.update"
    )!;
    store.updateProjectWebhook.mockRejectedValueOnce(new Error("Save failed"));
    await act(async () => update.click());
    expect(store.updateProjectWebhook).toHaveBeenCalledWith(
      expect.objectContaining({ title: "New channel" }), ["title"], { byCaller: true }
    );
    expect(container.querySelector('[role="alert"]')).toHaveTextContent("Save failed");
    expect(title).toHaveValue("New channel");
  });

  test("keeps direct-message configuration help in a shared non-failure alert footer", async () => {
    mocks.supportDirectMessage = true;
    const container = renderForm(true);
    const alert = container.querySelector('[role="note"]');
    expect(alert?.textContent).toContain("project.webhook.direct-messages-warning");
    expect(alert?.classList.contains("px-4")).toBe(true);
    expect(alert?.classList.contains("py-3")).toBe(true);
    const link = alert?.querySelector('a[target="_blank"]');
    expect(link?.textContent).toBe("common.configure-now");
    expect(link?.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(link?.classList.contains("min-h-7")).toBe(true);
    expect(link?.classList.contains("whitespace-normal")).toBe(true);
    expect(link?.classList.contains("border-control-border")).toBe(true);
    expect(link?.classList.contains("bg-background")).toBe(true);
  });

  test("invalidates deletion when the same form navigates to another webhook", async () => {
    const container = renderForm(false);
    act(() => [...container.querySelectorAll("button")].find((button) => button.textContent === "common.delete")?.click());
    expect(mocks.confirmation?.open).toBe(true);
    const originalConfirm = mocks.confirmation!.onConfirm;
    const { root } = rendered.at(-1)!;
    act(() => root.render(<ProjectWebhookForm allowEdit create={false}
      project={create(ProjectSchema, { name: "projects/other" })}
      webhook={create(WebhookSchema, { name: "projects/other/webhooks/next", title: "Other webhook", type: WebhookType.SLACK })} />));
    await act(async () => { await mocks.confirmation?.onConfirm(); await originalConfirm(); });
    expect(store.deleteProjectWebhook).not.toHaveBeenCalled();
    expect(mocks.confirmation?.open).toBe(false);
  });

  test("deletes the snapshotted webhook when its scope and permission remain current", async () => {
    store.deleteProjectWebhook.mockResolvedValueOnce(create(ProjectSchema, { name: "projects/p" }));
    const container = renderForm(false);
    act(() => [...container.querySelectorAll("button")].find((button) => button.textContent === "common.delete")?.click());
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    expect(store.deleteProjectWebhook).toHaveBeenCalledWith(expect.objectContaining({ name: "projects/p/webhooks/w", title: "release channel" }));
  });

  test("rechecks permission before confirmed webhook deletion", async () => {
    const container = renderForm(false);
    act(() => [...container.querySelectorAll("button")].find((button) => button.textContent === "common.delete")?.click());
    mocks.permission = false;
    await act(async () => { await mocks.confirmation?.onConfirm(); });
    mocks.permission = true;
    expect(store.deleteProjectWebhook).not.toHaveBeenCalled();
  });
  test("treats an empty URL on a saved webhook as redacted", () => {
    const container = renderForm(false);

    expect(container.textContent).toContain("project.webhook.url-hidden");
  });

  test("treats an empty URL on a new webhook as missing", () => {
    const container = renderForm(true);

    expect(container.textContent).not.toContain("project.webhook.url-hidden");
  });

  test("uses shared field spacing for the destination control", () => {
    const container = renderForm(true);

    expect(
      container.querySelector('[data-slot="form-field"]')
    ).not.toBeNull();
    expect(container.querySelector("#webhook-destination")).not.toHaveClass(
      "mt-1"
    );
  });
});
