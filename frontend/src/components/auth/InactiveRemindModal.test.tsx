import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  reportActivity: vi.fn(),
  logout: vi.fn(),
  timeoutMinutes: 15,
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/api", () => ({
  authServiceClientConnect: { reportActivity: mocks.reportActivity },
}));
vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({ email: "alice@example.com" }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      logout: mocks.logout,
      getWorkspaceProfile: () => ({
        inactiveSessionTimeout: { seconds: BigInt(mocks.timeoutMinutes * 60) },
      }),
    }),
  },
}));

import { storageKeyLastActivity } from "@/utils/storage-keys";
import { InactiveRemindModal } from "./InactiveRemindModal";

const storageKey = storageKeyLastActivity("alice@example.com");
const warning = () => screen.queryByText("auth.inactive-modal.title");
const wait = (minutes: number) =>
  act(() => vi.advanceTimersByTimeAsync(minutes * 60 * 1000));

describe("InactiveRemindModal", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    mocks.reportActivity.mockReset().mockResolvedValue({});
    mocks.logout.mockReset();
    mocks.timeoutMinutes = 15;
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  test("warns 3 minutes before the limit and signs out at the limit", async () => {
    render(<InactiveRemindModal />);
    await wait(11.9);
    expect(warning()).not.toBeInTheDocument();
    await wait(0.2);
    expect(warning()).toBeInTheDocument();
    expect(mocks.logout).not.toHaveBeenCalled();
    await wait(5);
    expect(mocks.logout).toHaveBeenCalledTimes(1);
    expect(mocks.logout).toHaveBeenCalledWith({ idle: true });
  });

  test.each([
    ["click", () => fireEvent.click(window)],
    ["keydown", () => fireEvent.keyDown(window)],
    ["popstate", () => fireEvent.popState(window)],
  ])("%s restarts the timer", async (_, act) => {
    render(<InactiveRemindModal />);
    await wait(14);
    act();
    await wait(1);
    expect(warning()).not.toBeInTheDocument();
    await wait(10);
    expect(mocks.logout).not.toHaveBeenCalled();
  });

  test("activity in another tab clears the warning", async () => {
    render(<InactiveRemindModal />);
    await wait(14);
    expect(warning()).toBeInTheDocument();
    localStorage.setItem(storageKey, String(Date.now()));
    await wait(0.1);
    expect(warning()).not.toBeInTheDocument();
    expect(mocks.reportActivity).toHaveBeenCalledTimes(1);
  });

  test("a click after waking up past the limit signs out", () => {
    render(<InactiveRemindModal />);
    // Timers do not run while the computer sleeps.
    vi.setSystemTime(Date.now() + 16 * 60 * 1000);
    fireEvent.click(window);
    expect(mocks.logout).toHaveBeenCalledWith({ idle: true });
  });

  test("a last activity from an earlier login does not sign out", async () => {
    localStorage.setItem(storageKey, String(Date.now() - 24 * 60 * 60 * 1000));
    render(<InactiveRemindModal />);
    await wait(1);
    expect(mocks.logout).not.toHaveBeenCalled();
  });

  test("reports activity at most once a minute, and only when there is some", async () => {
    render(<InactiveRemindModal />);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(1);
    fireEvent.click(window);
    await wait(0.5);
    fireEvent.click(window);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(1);
    // The last click is still reported once the minute is over.
    await wait(0.6);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(2);
    await wait(5);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(2);
  });

  test("retries a failed report", async () => {
    mocks.reportActivity.mockRejectedValueOnce(new Error("offline"));
    render(<InactiveRemindModal />);
    await wait(1.1);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(2);
    await wait(5);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(2);
  });

  test.each([0, -1])("a timeout of %d is off but activity is still reported", async (minutes) => {
    mocks.timeoutMinutes = minutes;
    render(<InactiveRemindModal />);
    await wait(120);
    expect(warning()).not.toBeInTheDocument();
    expect(mocks.logout).not.toHaveBeenCalled();
    expect(mocks.reportActivity).toHaveBeenCalledTimes(1);
  });

  test("reports in time for a timeout of one minute", async () => {
    mocks.timeoutMinutes = 1;
    render(<InactiveRemindModal />);
    fireEvent.click(window);
    await wait(0.55);
    expect(mocks.reportActivity).toHaveBeenCalledTimes(2);
  });

  test("the warning's buttons stay signed in or log out", async () => {
    render(<InactiveRemindModal />);
    await wait(13);
    fireEvent.click(screen.getByText("auth.inactive-modal.stay-signed-in"));
    expect(warning()).not.toBeInTheDocument();
    await wait(11);
    expect(warning()).not.toBeInTheDocument();
    await wait(2);
    fireEvent.click(screen.getByText("common.logout"));
    expect(mocks.logout).toHaveBeenCalledWith();
  });
});
