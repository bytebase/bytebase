import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  language: { value: "en-US" },
  workspaceLogo: { value: "" },
  changeLanguage: vi.fn(),
  emitStorageChangedEvent: vi.fn(),
  setDocumentTitle: vi.fn(),
  currentRoute: {
    value: {
      title: undefined as string | undefined,
    },
  },
}));

const originalLocalStorage = globalThis.localStorage;
const storage = new Map<string, string>();
const localStorageMock = {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => {
    storage.set(key, value);
  },
  removeItem: (key: string) => {
    storage.delete(key);
  },
  clear: () => {
    storage.clear();
  },
  key: (index: number) => Array.from(storage.keys())[index] ?? null,
  get length() {
    return storage.size;
  },
};

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    i18n: {
      get language() {
        return mocks.language.value;
      },
      changeLanguage: mocks.changeLanguage,
    },
  }),
}));

vi.mock("@/lib/i18n", () => ({
  default: { changeLanguage: mocks.changeLanguage },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (selector?: (state: { workspace?: { logo?: string } }) => unknown) => {
    const state = {
      workspace: mocks.workspaceLogo.value
        ? { logo: mocks.workspaceLogo.value }
        : undefined,
    };
    return selector ? selector(state) : state;
  },
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    currentRoute: mocks.currentRoute,
  },
}));

vi.mock("@/utils", () => ({
  emitStorageChangedEvent: mocks.emitStorageChangedEvent,
  setDocumentTitle: mocks.setDocumentTitle,
}));

vi.mock("@/utils/storage-keys", () => ({
  STORAGE_KEY_LANGUAGE: "bb.language",
}));

let AuthFooter: typeof import("./AuthFooter").AuthFooter;

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.language.value = "en-US";
  mocks.workspaceLogo.value = "";
  mocks.currentRoute.value.title = undefined;
  storage.clear();
  Object.defineProperty(globalThis, "localStorage", {
    value: localStorageMock,
    configurable: true,
  });
  ({ AuthFooter } = await import("./AuthFooter"));
});

afterEach(() => {
  Object.defineProperty(globalThis, "localStorage", {
    value: originalLocalStorage,
    configurable: true,
  });
});

describe("AuthFooter", () => {
  test("consolidates all six languages into a single menu trigger", () => {
    mocks.language.value = "ja-JP";
    render(<AuthFooter />);

    const trigger = screen.getByRole("button", { name: "日本語" });
    fireEvent.click(trigger);

    const items = screen.getAllByRole("menuitem");
    expect(items.map((item) => item.textContent)).toEqual([
      "English",
      "简体中文",
      "Español",
      "日本語",
      "Tiếng việt",
      "العربية",
    ]);
  });

  test("changes language, persists to storage, and updates document title on select", () => {
    mocks.currentRoute.value.title = "auth.sign-in";
    render(<AuthFooter />);

    fireEvent.click(screen.getByRole("button", { name: "English" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "简体中文" }));

    expect(mocks.changeLanguage).toHaveBeenCalledWith("zh-CN");
    expect(storage.get("bb.language")).toBe(JSON.stringify("zh-CN"));
    expect(mocks.emitStorageChangedEvent).toHaveBeenCalledTimes(1);
    expect(mocks.setDocumentTitle).toHaveBeenCalledWith("auth.sign-in");
  });

  test("shows Bytebase copyright by default and omits it for custom-logo workspaces", () => {
    const first = render(<AuthFooter />);
    expect(
      screen.getByText(/Bytebase\. All rights reserved\./)
    ).toBeInTheDocument();
    first.unmount();

    mocks.workspaceLogo.value = "https://example.com/logo.png";
    render(<AuthFooter />);
    expect(
      screen.queryByText(/Bytebase\. All rights reserved\./)
    ).not.toBeInTheDocument();
  });
});
