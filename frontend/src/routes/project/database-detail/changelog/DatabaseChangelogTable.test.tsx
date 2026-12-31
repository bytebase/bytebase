import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  shownTimestampModes,
  shownTimestampTruncates,
} from "@/test-utils/humanizeTs";
import { ChangelogSchema } from "@/types/proto-es/v1/changelog_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    push: vi.fn(),
    resolve: (href: string) => ({ href }),
  },
}));

vi.mock("@/utils/v1/changelog", () => ({
  changelogLink: () => "/projects/p1/databases/d1/changelogs/1",
}));

vi.mock("@/types", () => ({
  getTimeForPbTimestampProtoEs: () => new Date("2026-04-15T00:00:00Z").getTime(),
}));

vi.mock("@/components/HumanizeTs", async () => ({
  ...(await import("@/test-utils/humanizeTs")).humanizeTsStub(),
}));

import { router } from "@/app/router";
import { TIMESTAMP_COLUMN_WIDTH } from "@/components/timestampColumn";
import { DatabaseChangelogTable } from "./DatabaseChangelogTable";

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

const makeChangelog = (name: string) =>
  create(ChangelogSchema, {
    name,
    planTitle: `Plan ${name}`,
  });

beforeEach(() => {
  document.body.innerHTML = "";
});

describe("DatabaseChangelogTable", () => {
  test("provides a focusable history link even without a rollout title and navigates once", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DatabaseChangelogTable
        loading={false}
        changelogs={[create(ChangelogSchema, { name: "changelogs/1" })]}
      />
    );
    render();
    const link = container.querySelector("a")!;
    const destination = "/projects/p1/databases/d1/changelogs/1";
    expect(link.getAttribute("href")).toBe(destination);
    expect(link.tabIndex).toBe(0);
    expect(link.textContent).toContain("#1");
    link.click();
    expect(router.push).toHaveBeenCalledExactlyOnceWith(destination);
    unmount();
  });

  test("sizes the date to its form and lets the title fill", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DatabaseChangelogTable
        loading={false}
        changelogs={[makeChangelog("changelogs/1")]}
      />
    );

    render();

    const [, created, rollout] = Array.from(container.querySelectorAll("col"));
    expect(created.style.width).toBe(`${TIMESTAMP_COLUMN_WIDTH.compact}px`);
    expect(rollout.style.width).toBe("");
    const [, createdHeader, rolloutHeader] = Array.from(
      container.querySelectorAll("th")
    );
    expect(createdHeader.querySelector("[class*=cursor-col-resize]")).not.toBeNull();
    expect(rolloutHeader.querySelector("[class*=cursor-col-resize]")).toBeNull();
    // A widened date pushes the table past its box, and the title -- and the
    // handle that would undo it -- have to stay reachable.
    expect(container.firstElementChild?.className).toContain("overflow-x-auto");

    unmount();
  });

  test("dates each row in the embedded history form, fitted to its column", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DatabaseChangelogTable
        loading={false}
        changelogs={[
          create(ChangelogSchema, {
            name: "changelogs/1",
            createTime: timestampFromMs(Date.UTC(2026, 2, 2, 12)),
          }),
        ]}
      />
    );

    render();

    // A row in a list orients the reader; the changelog's own page testifies.
    expect(shownTimestampModes(container)).toEqual(["compact"]);
    expect(shownTimestampTruncates(container)).toEqual([true]);

    unmount();
  });

  test("separates changelog entries with dividers without alternating fills", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DatabaseChangelogTable
        loading={false}
        changelogs={[
          makeChangelog("changelogs/1"),
          makeChangelog("changelogs/2"),
        ]}
      />
    );

    render();

    const tbody = container.querySelector("tbody");

    expect(tbody?.rows).toHaveLength(2);
    expect(tbody?.rows[0].className).toContain("border-b");
    expect(tbody?.className).not.toContain("nth-child");

    unmount();
  });
});
