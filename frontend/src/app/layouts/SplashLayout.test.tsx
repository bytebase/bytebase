import { render } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { AUTH_SETUP_MODULE, AUTH_SIGNIN_MODULE } from "@/app/router/handles";
import { SplashLayout, SplashPanel } from "./SplashLayout";

const routeState = vi.hoisted(() => ({ routeName: "" }));

// The routed page, which may put a panel of its own in the left column.
vi.mock("react-router", () => ({
  Outlet: () => (
    <div data-testid="auth-page">
      <SplashPanel>
        <p>the page's own panel</p>
      </SplashPanel>
    </div>
  ),
  useMatches: () => [{ handle: { name: routeState.routeName } }],
}));

// jsdom has no matchMedia; `wide` is whether the viewport is at least lg.
function renderLayout(routeName: string, { wide = true } = {}) {
  routeState.routeName = routeName;
  window.matchMedia = ((query: string) => ({
    matches: wide,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => true,
  })) as unknown as typeof window.matchMedia;
  return render(<SplashLayout />);
}

describe("SplashLayout", () => {
  test("renders a page alone in one full-width column, whatever panel the page offers", () => {
    const { container, getByTestId, queryByText } = renderLayout(
      AUTH_SIGNIN_MODULE
    );

    const columns = container.firstElementChild?.children ?? [];
    expect(columns).toHaveLength(1);
    expect(columns[0]).toContainElement(getByTestId("auth-page"));
    expect(columns[0]).not.toHaveClass("lg:w-1/2");
    expect(columns[0]).not.toHaveClass("lg:flex-none");
    expect(queryByText("the page's own panel")).not.toBeInTheDocument();
  });

  test("gives the left column to the setup wizard's panel from lg", () => {
    const { container, getByText, getByTestId } =
      renderLayout(AUTH_SETUP_MODULE);

    const panel = getByText("the page's own panel");
    const [leftColumn, rightColumn] = container.firstElementChild?.children ?? [];
    expect(leftColumn).toContainElement(panel);
    expect(rightColumn).toContainElement(getByTestId("auth-page"));
    expect(rightColumn).not.toContainElement(panel);
    expect(rightColumn).toHaveClass("lg:w-1/2", "lg:flex-none");
  });

  test("keeps the setup wizard's panel in view, one window tall, while the page scrolls", () => {
    const { container } = renderLayout(AUTH_SETUP_MODULE);

    const [leftColumn] = container.firstElementChild?.children ?? [];
    expect(leftColumn).toHaveClass("lg:sticky", "lg:top-0", "lg:h-dvh");
  });

  test.each([
    { route: AUTH_SIGNIN_MODULE, wide: true, aligned: "centered" },
    { route: AUTH_SETUP_MODULE, wide: true, aligned: "top" },
    { route: AUTH_SETUP_MODULE, wide: false, aligned: "top" },
  ])("aligns the $route page's column to the $aligned (wide: $wide)", ({
    route,
    wide,
    aligned,
  }) => {
    const { getByTestId } = renderLayout(route, { wide });

    const column = getByTestId("auth-page").parentElement;
    if (aligned === "top") {
      expect(column).toHaveClass("justify-start");
      expect(column).not.toHaveClass("justify-center");
    } else {
      expect(column).toHaveClass("justify-center");
    }
  });

  test("gives the setup page no slot below lg, where the left column is hidden", () => {
    const { getByTestId, queryByText } = renderLayout(AUTH_SETUP_MODULE, {
      wide: false,
    });

    expect(getByTestId("auth-page")).toBeInTheDocument();
    expect(queryByText("the page's own panel")).not.toBeInTheDocument();
  });

  test("uses the tinted canvas background on standard auth routes and plain background on setup", () => {
    const signin = renderLayout(AUTH_SIGNIN_MODULE);
    expect(signin.getByTestId("auth-page").parentElement).toHaveClass(
      "bg-control-bg"
    );
    signin.unmount();

    const setup = renderLayout(AUTH_SETUP_MODULE);
    expect(setup.getByTestId("auth-page").parentElement).toHaveClass(
      "bg-background"
    );
    expect(setup.getByTestId("auth-page").parentElement).not.toHaveClass(
      "bg-control-bg"
    );
  });
});
