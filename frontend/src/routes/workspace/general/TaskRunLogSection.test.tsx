import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createRef } from "react";
import { act } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { TaskRunLogSection } from "./TaskRunLogSection";
import type { SectionHandle } from "./useSettingSection";

const mocks = vi.hoisted(() => ({
  days: 0,
  updateWorkspaceProfile: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/stores/app", () => {
  const state = () => ({
    getWorkspaceProfile: () => ({ taskRunLogRetentionDays: mocks.days }),
    updateWorkspaceProfile: mocks.updateWorkspaceProfile,
  });
  return {
    useAppStore: Object.assign(
      <T,>(selector: (s: ReturnType<typeof state>) => T) => selector(state()),
      { getState: state }
    ),
  };
});

const renderSection = (allowEdit = true) => {
  const ref = createRef<SectionHandle>();
  render(
    <TaskRunLogSection ref={ref} allowEdit={allowEdit} onDirtyChange={() => {}} />
  );
  return {
    handle: () => ref.current as SectionHandle,
    keepForever: () => screen.getByRole("switch", {name: "settings.general.workspace.task-run-log.keep-forever"}),
    days: () => screen.getByRole("textbox") as HTMLInputElement,
  };
};

const typeDays = (input: HTMLInputElement, value: string) => {
  fireEvent.focus(input);
  fireEvent.change(input, { target: { value } });
  fireEvent.blur(input);
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.days = 0;
  mocks.updateWorkspaceProfile.mockImplementation(
    async ({ payload }: { payload: { taskRunLogRetentionDays: number } }) => {
      mocks.days = payload.taskRunLogRetentionDays;
    }
  );
});

describe("TaskRunLogSection", () => {
  test("keeps logs forever by default", () => {
    const section = renderSection();
    expect(section.keepForever().getAttribute("aria-checked")).toBe("true");
    expect(section.days().disabled).toBe(true);
    expect(section.handle().isDirty()).toBe(false);
  });

  test("saves a period, then forever again", async () => {
    const section = renderSection();
    fireEvent.click(section.keepForever());
    typeDays(section.days(), "30");
    await waitFor(() => expect(section.handle().isDirty()).toBe(true));
    await act(() => section.handle().update());
    expect(mocks.updateWorkspaceProfile.mock.calls[0][0]).toMatchObject({
      payload: { taskRunLogRetentionDays: 30 },
      updateMask: {
        paths: ["value.workspace_profile.task_run_log_retention_days"],
      },
    });
    expect(section.handle().isDirty()).toBe(false);
    expect(section.days().value).toBe("30");

    fireEvent.click(section.keepForever());
    await act(() => section.handle().update());
    expect(mocks.updateWorkspaceProfile.mock.calls[1][0]).toMatchObject({
      payload: { taskRunLogRetentionDays: 0 },
    });
  });

  test("an empty period changes nothing", () => {
    mocks.days = 90;
    const section = renderSection();
    typeDays(section.days(), "");
    expect(section.handle().isDirty()).toBe(false);
  });

  test("revert restores the saved period", () => {
    mocks.days = 90;
    const section = renderSection();
    fireEvent.click(section.keepForever());
    expect(section.handle().isDirty()).toBe(true);
    act(() => section.handle().revert());
    expect(section.handle().isDirty()).toBe(false);
    expect(section.days().value).toBe("90");
  });

  test("is read-only without permission", () => {
    mocks.days = 90;
    const section = renderSection(false);
    expect(section.days().disabled).toBe(true);
    expect(section.keepForever().getAttribute("aria-disabled")).toBe("true");
  });
});
