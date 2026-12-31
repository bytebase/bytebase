import { within } from "@testing-library/react";
import type { MouseEventHandler, ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { ProjectTable } from "./ProjectTable";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/components/ui/ellipsis-text", () => ({
  EllipsisText: ({ children }: { children: React.ReactNode }) => (
    <span>{children}</span>
  ),
}));

vi.mock("@/components/ProjectLabel", () => ({
  ProjectLabel: ({
    children,
    className,
    link,
    onClick,
    projectName,
  }: {
    children: ReactNode;
    className?: string;
    link?: boolean;
    onClick?: MouseEventHandler<HTMLAnchorElement>;
    projectName: string;
  }) =>
    link ? (
      <a
        className={className}
        data-project-name={projectName}
        data-project-id={projectName.split("/").at(-1)}
        onClick={(e) => {
          e.stopPropagation();
          onClick?.(e);
        }}
      >
        {children}
      </a>
    ) : (
      <span className={className}>{children}</span>
    ),
}));

const project = {
  name: "projects/sample",
  title: "Sample Project",
  labels: {},
} as Project;

describe("ProjectTable", () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;

  beforeEach(() => {
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => {
      root.unmount();
    });
    container.remove();
    vi.clearAllMocks();
  });

  test("selects only eligible rows on this page and never drops out-of-scope selections", () => {
    const other = { ...project, name: "projects/other", title: "Other" };
    const locked = { ...project, name: "projects/default", title: "Unassigned" };
    const offPage = "projects/elsewhere";
    const onSelectedChange = vi.fn();
    const draw = (names: string[], rows = [project, other, locked]) => {
      act(() => root.render(
        <ProjectTable showSelection projectList={rows}
          selectedProjectNames={names} onSelectedChange={onSelectedChange} />
      ));
      return within(container).getByRole("checkbox", {name:"list.select-loaded"});
    };
    const header = draw([offPage, locked.name]);
    expect(header).toHaveAttribute("aria-checked", "false");
    expect(within(container).getByRole("checkbox", {name:/Unassigned/})).toHaveAttribute("aria-disabled","true");
    act(() => within(container).getByRole("checkbox", {name:/Sample Project/}).click());
    expect(onSelectedChange).toHaveBeenCalledTimes(1);
    draw(onSelectedChange.mock.calls[0][0]);
    expect(header).toHaveAttribute("aria-checked", "mixed");
    act(() => header.click());
    expect(onSelectedChange).toHaveBeenLastCalledWith([offPage, locked.name, project.name, other.name]);
    draw(onSelectedChange.mock.calls[1][0]);
    expect(header).toHaveAttribute("aria-checked", "true");
    act(() => header.click());
    expect(onSelectedChange).toHaveBeenLastCalledWith([offPage, locked.name]);
    const disabled = draw([offPage], [locked]);
    expect(disabled).toHaveAttribute("aria-disabled","true");
    act(() => disabled.click());
    expect(onSelectedChange).toHaveBeenCalledTimes(3);
  });

  test("renders project ID as text and title as a settings table link", () => {
    act(() => {
      root.render(<ProjectTable projectList={[project]} showActions />);
    });

    const links = [...container.querySelectorAll("a")];
    expect(links).toHaveLength(1);
    expect(links[0].dataset.projectName).toBe("projects/sample");
    expect(links[0].dataset.projectId).toBe("sample");
    expect(links[0].textContent).toBe("Sample Project");
    expect(container.textContent).toContain("sample");
  });

  test("keeps plain clicks on settings table links native without a row click handler", () => {
    act(() => {
      root.render(<ProjectTable projectList={[project]} showActions />);
    });

    const links = [...container.querySelectorAll("a")];
    expect(links).toHaveLength(1);
    for (const link of links) {
      const notPrevented = link.dispatchEvent(
        new MouseEvent("click", {
          bubbles: true,
          cancelable: true,
        })
      );
      expect(notPrevented).toBe(true);
    }
  });

  test("routes plain row clicks through the row click handler", () => {
    const onRowClick = vi.fn();

    act(() => {
      root.render(
        <ProjectTable
          projectList={[project]}
          showActions
          onRowClick={onRowClick}
        />
      );
    });

    expect(container.querySelectorAll("a")).toHaveLength(0);

    const row = container.querySelector("tbody tr");
    expect(row).not.toBeNull();
    const event = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
    });
    const notPrevented = row?.dispatchEvent(event);
    expect(notPrevented).toBe(true);

    expect(onRowClick).toHaveBeenCalledTimes(1);
    expect(onRowClick.mock.calls[0][0]).toBe(project);
  });

  test("provides a focusable native title button that selects a project once", () => {
    const onRowClick = vi.fn();

    act(() => {
      root.render(
        <ProjectTable projectList={[project]} onRowClick={onRowClick} />
      );
    });

    const button = within(container).getByRole("button", {
      name: "Sample Project",
    });
    expect(button.tagName).toBe("BUTTON");
    expect(button).toHaveAttribute("type", "button");
    expect(button.tabIndex).toBe(0);
    button.focus();
    expect(document.activeElement).toBe(button);

    act(() => button.click());

    expect(onRowClick).toHaveBeenCalledTimes(1);
    expect(onRowClick.mock.calls[0][0]).toBe(project);
    expect(onRowClick.mock.calls[0][1].target).toBe(button);
    expect(container.querySelector("tbody tr")).not.toHaveAttribute("tabindex");
    expect(container.querySelectorAll("a")).toHaveLength(0);
  });

  test.each(["ctrlKey", "metaKey"] as const)(
    "preserves %s when the project title button selects a project",
    (modifier) => {
      const onRowClick = vi.fn();

      act(() => {
        root.render(
          <ProjectTable projectList={[project]} onRowClick={onRowClick} />
        );
      });

      const button = within(container).getByRole("button", {
        name: "Sample Project",
      });
      const notPrevented = button.dispatchEvent(
        new MouseEvent("click", {
          bubbles: true,
          cancelable: true,
          [modifier]: true,
        })
      );

      expect(notPrevented).toBe(true);
      expect(onRowClick).toHaveBeenCalledTimes(1);
      expect(onRowClick.mock.calls[0][0]).toBe(project);
      expect(onRowClick.mock.calls[0][1][modifier]).toBe(true);
    }
  );

  test("passes modified row clicks through the row click handler", () => {
    const onRowClick = vi.fn();

    act(() => {
      root.render(
        <ProjectTable
          projectList={[project]}
          showActions
          onRowClick={onRowClick}
        />
      );
    });

    expect(container.querySelectorAll("a")).toHaveLength(0);

    const row = container.querySelector("tbody tr");
    expect(row).not.toBeNull();
    const modifiedNotPrevented = row?.dispatchEvent(
      new MouseEvent("click", {
        bubbles: true,
        cancelable: true,
        metaKey: true,
      })
    );
    expect(modifiedNotPrevented).toBe(true);

    expect(onRowClick).toHaveBeenCalledTimes(1);
    expect(onRowClick.mock.calls[0][0]).toBe(project);
    expect(onRowClick.mock.calls[0][1].metaKey).toBe(true);
  });

  test("renders a state column when requested", () => {
    act(() => {
      root.render(
        <ProjectTable
          projectList={[
            { ...project, state: State.ACTIVE },
            {
              name: "projects/archived",
              title: "Archived Project",
              labels: {},
              state: State.DELETED,
            } as Project,
          ]}
          showState
        />
      );
    });

    const headers = [...container.querySelectorAll("thead th")].map(
      (th) => th.textContent
    );
    expect(headers).toContain("common.state");
    expect(container.textContent).toContain("common.active");
    expect(container.textContent).toContain("common.archived");
  });

  test("adds a secondary ID in picker layout without changing the title button's accessible name", () => {
    const onRowClick = vi.fn();
    act(() => {
      root.render(
        <ProjectTable projectList={[project]} pickerLayout showLabels={false} onRowClick={onRowClick} />
      );
    });

    expect(within(container).getAllByText("sample")).toHaveLength(2);
    const button = within(container).getByRole("button", { name: "Sample Project" });
    expect(button).not.toHaveTextContent("sample");
    button.dispatchEvent(new MouseEvent("click", { bubbles: true, metaKey: true }));
    expect(onRowClick).toHaveBeenCalledWith(project, expect.objectContaining({ metaKey: true }));

    act(() => root.render(<ProjectTable projectList={[project]} />));
    expect(within(container).getAllByText("sample")).toHaveLength(1);
  });
});
