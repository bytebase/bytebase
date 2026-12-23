import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EXTERNAL_URL_PLACEHOLDER } from "../gitopsWorkflowYaml";
import { FilesSection } from "./FilesSection";

const mocks = vi.hoisted(() => ({
  writeTextToClipboard: vi.fn(),
  notify: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => undefined },
  useTranslation: () => ({ t: (key: string) => key }),
  Trans: ({ i18nKey, components }: { i18nKey: string; components?: { code?: ReactNode } }) => (
    <>{i18nKey}{components?.code}</>
  ),
}));
vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard: mocks.writeTextToClipboard,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => ({ notify: mocks.notify }) },
}));

beforeEach(() => {
  vi.clearAllMocks();
  mocks.writeTextToClipboard.mockResolvedValue(true);
});
afterEach(cleanup);

const path = ".github/workflows/bytebase.yml";
const content = "name: Bytebase\n".repeat(14);

function renderFiles(urlMissing = false) {
  render(
    <FilesSection
      declarative={false}
      provider="github"
      waitingFor={[]}
      steps={{
        folder: "migrations",
        repositoryName: "",
        repositoryUrl: "",
        files: [{ path, content: urlMissing ? `url: ${EXTERNAL_URL_PLACEHOLDER}` : content }],
        urlMissing,
        exportCandidates: [],
        schemaDatabase: undefined,
        schemaExport: undefined,
        onSchemaDatabaseChange: vi.fn(),
      }}
    />
  );
}

test("keeps file-content Copy primary and path Copy secondary", async () => {
  renderFiles();
  const copy = screen.getByRole("button", { name: "common.copy-file-contents" });
  const copyPath = screen.getByRole("button", { name: "gitops.setup.files.copy-path" });
  expect(copy).toHaveClass("bg-primary", "text-primary-text", "h-7", "text-xs", "gap-1.5");
  expect(copy).not.toHaveClass("border-control-border");
  expect(copy.querySelector("svg")).toHaveAttribute("width", "14");
  expect(copyPath).toHaveClass("h-6", "text-control");
  expect(copyPath).not.toHaveClass("bg-primary");

  await act(async () => fireEvent.click(copy));
  expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(content);
  expect(mocks.notify).toHaveBeenCalledExactlyOnceWith({
    module: "bytebase",
    style: "SUCCESS",
    title: "common.copied",
  });
});

test("retains missing-URL disabling without disabling path Copy", async () => {
  renderFiles(true);
  const alert = screen.getByRole("alert");
  expect(alert).toHaveTextContent("gitops.setup.files.url-missing");
  expect(alert).toHaveClass("text-main", "text-sm", "leading-5", "px-4", "py-3");
  expect(alert).not.toHaveClass("text-warning");
  expect(alert.querySelectorAll("svg")).toHaveLength(1);
  expect(alert.querySelector("mark")).toHaveClass("text-main", "bg-warning/20");
  expect(screen.getByText(EXTERNAL_URL_PLACEHOLDER, { selector: "pre mark" })).toHaveClass("text-warning");
  const copy = screen.getByRole("button", { name: "gitops.setup.files.copy-off" });
  const copyPath = screen.getByRole("button", { name: "gitops.setup.files.copy-path" });
  expect(copy).toBeDisabled();
  expect(copyPath).toBeEnabled();

  await act(async () => fireEvent.click(copy));
  expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
  await act(async () => fireEvent.click(copyPath));
  expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(path);
});
