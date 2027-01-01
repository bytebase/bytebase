import { Code, ConnectError } from "@connectrpc/connect";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { act, type ComponentProps } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { toastManager } from "@/lib/toast";

vi.mock("@/hooks/useMediaQuery", () => ({
  useMediaQuery: () => false,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

import { AccessGrantActions } from "./AccessGrantActions";

afterEach(cleanup);
afterEach(() => { vi.restoreAllMocks(); });

describe("AccessGrantActions", () => {
  function renderActions(
    overrides: Partial<ComponentProps<typeof AccessGrantActions>> = {}
  ) {
    const props: ComponentProps<typeof AccessGrantActions> = {
      issue: "projects/p1/issues/42",
      status: "ACTIVE",
      expireTimeMs: Date.now() + 86_400_000,
      canActivate: true,
      canRevoke: true,
      onActivate: vi.fn(),
      onRevoke: vi.fn(),
      ...overrides,
    };
    const view = render(<AccessGrantActions {...props} />);
    return {
      ...props,
      rerender: (next: Partial<ComponentProps<typeof AccessGrantActions>>) =>
        view.rerender(<AccessGrantActions {...props} {...next} />),
    };
  }

  async function openConfirmation(label: string) {
    fireEvent.click(screen.getByRole("button", { name: "common.more" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: label }));
    return screen.findByRole("dialog", { name: label });
  }

  test("keeps issue navigation visible as a labeled icon link", () => {
    renderActions();
    const link = screen.getByRole("link", { name: "sql-editor.view-issue" });
    expect(link).toHaveAttribute("href", "/projects/p1/issues/42");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link.querySelector("svg")).toBeInTheDocument();
    expect(link.textContent).toBe("");
    expect(screen.queryByRole("menuitem")).not.toBeInTheDocument();
  });

  test("opens the menu for a click made as soon as the button appears", async () => {
    const container = document.body.appendChild(document.createElement("div"));
    // Mutation observers run after the commit but before React's passive effects.
    const observer = new MutationObserver(() => {
      observer.disconnect();
      fireEvent.click(screen.getByRole("button", { name: "common.more" }));
    });
    observer.observe(container, { childList: true, subtree: true });
    // act() would run the passive effects before the observer.
    vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", false);
    const root = createRoot(container);
    try {
      root.render(
        <AccessGrantActions
          status="ACTIVE"
          canActivate
          canRevoke
          onActivate={vi.fn()}
          onRevoke={vi.fn()}
        />
      );
      await vi.waitFor(() => expect(container.childElementCount).toBe(1));
      await new Promise((resolve) => setTimeout(resolve, 100));
      expect(screen.getByRole("menuitem")).toBeInTheDocument();
    } finally {
      root.unmount();
      container.remove();
      vi.unstubAllGlobals();
    }
  });

  test.each([
    { status: "ACTIVE", action: "revoke", allowed: true },
    { status: "REVOKED", action: "activate", allowed: true },
    { status: "ACTIVE", action: "revoke", allowed: false },
    { status: "REVOKED", action: "activate", allowed: false },
    { status: "PENDING", action: "none", allowed: false },
  ] as const)(
    "offers only the permitted $action action for status $status (allowed=$allowed)",
    async ({ status, action, allowed }) => {
      const props = renderActions({
        status,
        issue: undefined,
        expireTimeMs: undefined,
        canActivate: action === "none" || (action === "activate" && allowed),
        canRevoke: action === "none" || (action === "revoke" && allowed),
      });
      expect(screen.queryByRole("link")).not.toBeInTheDocument();
      if (!allowed) {
        expect(
          screen.queryByRole("button", { name: "common.more" })
        ).not.toBeInTheDocument();
        return;
      }
      fireEvent.click(screen.getByRole("button", { name: "common.more" }));
      expect(await screen.findAllByRole("menuitem")).toHaveLength(1);
      expect(
        screen.getByRole("menuitem", { name: `sql-editor.${action}-access` })
      ).toBeInTheDocument();
      expect(props.onActivate).not.toHaveBeenCalled();
      expect(props.onRevoke).not.toHaveBeenCalled();
    }
  );

  test.each([
    { status: "ACTIVE", offsetMs: -60_000 },
    { status: "REVOKED", offsetMs: -60_000 },
    { status: "ACTIVE", offsetMs: 0 },
    { status: "REVOKED", offsetMs: 0 },
  ] as const)(
    "hides state-changing actions at expiration ($status, $offsetMs ms)",
    ({ status, offsetMs }) => {
      const nowMs = Date.now();
      const clock = vi.spyOn(Date, "now").mockReturnValue(nowMs);
      try {
        renderActions({
          status,
          expireTimeMs: nowMs + offsetMs,
        });
        expect(
          screen.queryByRole("button", { name: "common.more" })
        ).not.toBeInTheDocument();
        expect(
          screen.getByRole("link", { name: "sql-editor.view-issue" })
        ).toBeInTheDocument();
      } finally {
        clock.mockRestore();
      }
    }
  );

  test("dismisses activation confirmation when a revoked grant expires", async () => {
    let nowMs = Date.now();
    const deadlineMs = nowMs + 250;
    const clock = vi.spyOn(Date, "now").mockImplementation(() => nowMs);
    try {
      const props = renderActions({
        status: "REVOKED",
        expireTimeMs: deadlineMs,
      });
      const popup = await openConfirmation("sql-editor.activate-access");
      expect(popup).toBeVisible();
      nowMs = deadlineMs;
      await waitFor(
        () => expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      );
      expect(
        screen.queryByRole("button", { name: "common.more" })
      ).not.toBeInTheDocument();
      expect(props.onActivate).not.toHaveBeenCalled();
    } finally {
      cleanup();
      clock.mockRestore();
    }
  });

  test("does not activate after expiration even before the deadline timer fires", async () => {
    let nowMs = Date.now();
    const deadlineMs = nowMs + 60_000;
    const clock = vi.spyOn(Date, "now").mockImplementation(() => nowMs);
    try {
      const props = renderActions({
        status: "REVOKED",
        expireTimeMs: deadlineMs,
      });
      const popup = await openConfirmation("sql-editor.activate-access");
      nowMs = deadlineMs;
      fireEvent.click(
        within(popup).getByRole("button", {
          name: "sql-editor.activate-access",
        })
      );
      expect(props.onActivate).not.toHaveBeenCalled();
    } finally {
      cleanup();
      clock.mockRestore();
    }
  });

  test.each([
    { status: "ACTIVE", action: "revoke" },
    { status: "REVOKED", action: "activate" },
  ] as const)(
    "requires explicit confirmation to $action",
    async ({ status, action }) => {
      const props = renderActions({
        status,
        issue: undefined,
        expireTimeMs: undefined,
      });
      const label = `sql-editor.${action}-access`;
      const popup = await openConfirmation(label);
      expect(popup).not.toHaveAttribute("aria-modal", "true");
      expect(
        within(popup).getByText(`sql-editor.${action}-confirm`)
      ).toBeVisible();
      expect(props.onActivate).not.toHaveBeenCalled();
      expect(props.onRevoke).not.toHaveBeenCalled();
      fireEvent.click(
        within(popup).getByRole("button", { name: "common.cancel" })
      );
      await waitFor(() =>
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      );
      expect(props.onActivate).not.toHaveBeenCalled();
      expect(props.onRevoke).not.toHaveBeenCalled();

      const confirmation = await openConfirmation(label);
      fireEvent.click(
        within(confirmation).getByRole("button", { name: label })
      );
      await waitFor(() =>
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      );
      expect(
        action === "revoke" ? props.onRevoke : props.onActivate
      ).toHaveBeenCalledTimes(1);
      expect(
        action === "revoke" ? props.onActivate : props.onRevoke
      ).not.toHaveBeenCalled();
    }
  );

  test("dismisses confirmation with Escape without changing the grant", async () => {
    const props = renderActions();
    const popup = await openConfirmation("sql-editor.revoke-access");
    fireEvent.keyDown(popup, { key: "Escape" });
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    );
    expect(props.onRevoke).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "common.more" })).toHaveFocus()
    );
  });

  test("dismisses confirmation when clicking outside without changing the grant", async () => {
    const props = renderActions();
    render(<button type="button">Outside</button>);
    await openConfirmation("sql-editor.revoke-access");
    const outside = screen.getByRole("button", { name: "Outside" });
    fireEvent.pointerDown(outside, { button: 0, pointerType: "mouse" });
    fireEvent.mouseDown(outside, { button: 0 });
    fireEvent.mouseUp(outside, { button: 0 });
    fireEvent.click(outside);
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    );
    expect(props.onRevoke).not.toHaveBeenCalled();
  });

  test.each(["permission", "status"])(
    "discards confirmation after the grant loses its eligible %s",
    async (changed) => {
      const props = renderActions();
      await openConfirmation("sql-editor.revoke-access");
      props.rerender(
        changed === "permission" ? { canRevoke: false } : { status: "PENDING" }
      );
      await waitFor(() =>
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      );
      expect(props.onRevoke).not.toHaveBeenCalled();
      props.rerender({});
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(props.onRevoke).not.toHaveBeenCalled();
    }
  );

  test("prevents repeat submission while a write is pending", async () => {
    let resolveWrite!: () => void;
    const onRevoke = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          resolveWrite = resolve;
        })
    );
    renderActions({ onRevoke });
    const popup = await openConfirmation("sql-editor.revoke-access");
    const confirm = within(popup).getByRole("button", {
      name: "sql-editor.revoke-access",
    });
    fireEvent.click(confirm);
    await waitFor(() => expect(onRevoke).toHaveBeenCalledTimes(1));
    expect(confirm).toBeDisabled();
    expect(
      within(popup).getByRole("button", { name: "common.cancel" })
    ).toBeDisabled();
    fireEvent.click(confirm);
    expect(onRevoke).toHaveBeenCalledTimes(1);
    expect(popup).toBeVisible();
    await act(async () => resolveWrite());
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    );
  });

  test.each([
    { status: "ACTIVE", action: "revoke" },
    { status: "REVOKED", action: "activate" },
  ] as const)(
    "keeps long $action failures and retry inside a scrollable confirmation",
    async ({ status, action }) => {
      const notify = vi.spyOn(toastManager, "add");
      const message = `Request failed: ${"a".repeat(240)}`;
      const submit = vi.fn().mockRejectedValueOnce(new ConnectError(message, Code.FailedPrecondition))
        .mockResolvedValueOnce(undefined);
      renderActions({
        status,
        ...(action === "revoke" ? { onRevoke: submit } : { onActivate: submit }),
      });
      const label = `sql-editor.${action}-access`;
      const popup = await openConfirmation(label);
      const confirm = within(popup).getByRole("button", { name: label });
      fireEvent.click(confirm);
      const failure = await within(popup).findByRole("alert");
      expect(failure).toHaveTextContent(message);
      expect(notify).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ type: "error", description: message })
      );
      expect(popup).toHaveClass("max-h-[var(--available-height)]", "overflow-y-auto");
      expect(failure).not.toHaveClass("overflow-y-auto");
      expect(confirm).toBeEnabled();
      fireEvent.click(confirm);
      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
      expect(submit).toHaveBeenCalledTimes(2);
    }
  );

  test("an unconfirmed revoke cannot be repeated by reopening the confirmation", async () => {
    const notify = vi.spyOn(toastManager, "add");
    const onRevoke = vi.fn().mockRejectedValue(new ConnectError("offline", Code.Unavailable));
    renderActions({ onRevoke });
    const label = "sql-editor.revoke-access";
    const popup = await openConfirmation(label);
    fireEvent.click(within(popup).getByRole("button", { name: label }));
    expect(await within(popup).findByRole("alert")).toHaveTextContent("common.action-outcome-unknown");
    expect(notify).not.toHaveBeenCalled();
    expect(within(popup).getByRole("button", { name: label })).toBeDisabled();
    fireEvent.click(within(popup).getByRole("button", { name: "common.cancel" }));
    await waitFor(() => expect(popup).not.toBeInTheDocument());
    const reopened = await openConfirmation(label);
    expect(within(reopened).getByRole("button", { name: label })).toBeDisabled();
    expect(onRevoke).toHaveBeenCalledTimes(1);
  });
});
