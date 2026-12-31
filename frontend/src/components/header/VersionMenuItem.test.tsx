import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  serverInfo: {
    version: "1.0.0",
    gitCommit: "backend123",
    saas: false,
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useServerInfo: () => mocks.serverInfo,
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenuSeparator: () => <div data-testid="version-separator" />,
}));

let VersionMenuItem: typeof import("./VersionMenuItem").VersionMenuItem;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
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
        container.remove();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.serverInfo = {
    version: "1.0.0",
    gitCommit: "backend123",
    saas: false,
  };
  ({ VersionMenuItem } = await import("./VersionMenuItem"));
});

describe("VersionMenuItem", () => {
  test("renders formatted version and shortened git hashes on self-hosted", () => {
    const { container, render, unmount } = renderIntoContainer(
      <VersionMenuItem />
    );
    render();

    expect(container.textContent).toContain("v1.0.0");
    expect(container.textContent).toContain("BE backend");
    expect(container.textContent).toContain("FE ");
    unmount();
  });

  test("renders nothing in SaaS/cloud mode", () => {
    mocks.serverInfo = {
      version: "1.0.0",
      gitCommit: "backend123",
      saas: true,
    };
    const { container, render, unmount } = renderIntoContainer(
      <VersionMenuItem />
    );
    render();

    expect(container).toBeEmptyDOMElement();
    unmount();
  });
});
