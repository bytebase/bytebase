import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { MouseEvent, ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectSchema, type Project } from "@/types/proto-es/v1/project_service_pb";

type PickerProps = {
  onSelectProject: (project: Project, event: MouseEvent<HTMLElement>) => void;
  toolbarActions?: ReactNode;
  scrollAreaClassName?: string;
};

const selected = create(ProjectSchema, { name: "projects/selected", title: "Selected project" });
const mocks = vi.hoisted(() => ({ select: vi.fn(), pickerProps: undefined as PickerProps | undefined }));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/ProjectPicker", () => ({
  ProjectPicker: (props: PickerProps) => {
    mocks.pickerProps = props;
    return (
      <div>
        <div role="toolbar" aria-label="Project toolbar">{props.toolbarActions}</div>
        <button onClick={(event) => props.onSelectProject(selected, event)}>Select project</button>
      </div>
    );
  },
}));

import { WelcomeProjects } from "./WelcomeProjects";

beforeEach(() => {
  vi.clearAllMocks();
  mocks.pickerProps = undefined;
});

describe("WelcomeProjects", () => {
  test("keeps a named Projects section and composes the fallback Agent in the shared toolbar", () => {
    render(<WelcomeProjects onSelectProject={mocks.select} action={<button>Fallback Agent</button>} />);
    const region = screen.getByRole("region", { name: "common.projects" });
    expect(within(region).getByRole("heading", { level: 2, name: "common.projects" })).toBeVisible();
    const toolbar = within(region).getByRole("toolbar", { name: "Project toolbar" });
    expect(within(toolbar).getByRole("button", { name: "Fallback Agent" })).toBeVisible();
    expect(mocks.pickerProps?.scrollAreaClassName).toBeUndefined();
  });

  test.each([false, true])("preserves SQL project selection and modified clicks: modified=%s", (modified) => {
    render(<WelcomeProjects onSelectProject={mocks.select} />);
    fireEvent.click(screen.getByRole("button", { name: "Select project" }), { metaKey: modified });
    expect(mocks.select).toHaveBeenCalledExactlyOnceWith(selected, expect.objectContaining({ metaKey: modified }));
  });

  test("does not add project creation or query commands to the inline picker", () => {
    render(<WelcomeProjects onSelectProject={mocks.select} />);
    expect(mocks.pickerProps?.toolbarActions).toBeUndefined();
    expect(screen.queryByRole("button", { name: /new.project|query.database/i })).toBeNull();
  });
});
