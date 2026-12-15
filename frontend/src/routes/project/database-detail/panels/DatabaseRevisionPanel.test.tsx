import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { Revision_Type, RevisionSchema } from "@/types/proto-es/v1/revision_service_pb";
import { DatabaseRevisionPanel } from "./DatabaseRevisionPanel";

const mocks = vi.hoisted(() => ({ deleteRevision: vi.fn(), refresh: vi.fn(), getRevision: vi.fn() }));
const revisions = ["1", "2"].map((id) => create(RevisionSchema, {
  name: `instances/i/databases/db/revisions/${id}`, version: id, type: Revision_Type.VERSIONED,
}));
const deleteSurfaces = [
  { surface: "dialog", type: Revision_Type.VERSIONED },
  { surface: "popover", type: Revision_Type.DECLARATIVE },
];
vi.mock("@/stores/app", () => ({ useAppStore: (selector: (s: unknown) => unknown) => selector({ deleteRevision: mocks.deleteRevision, listRevisionsByDatabase: vi.fn() }) }));
vi.mock("@/api", () => ({ revisionServiceClientConnect: { getRevision: mocks.getRevision } }));
vi.mock("@/hooks/usePagedData", () => ({
  usePagedData: () => ({ dataList: revisions, refresh: mocks.refresh, pageSize: 20, pageSizeOptions: [20] }),
  PagedTableFooter: () => null,
}));
vi.mock("../revision/ImportRevisionSheet", () => ({ ImportRevisionSheet: () => null }));
vi.mock("../revision/DatabaseRevisionTable", () => ({
  DatabaseRevisionTable: ({ selectedNames, onSelectedNamesChange }: { selectedNames: Set<string>; onSelectedNamesChange: (names: Set<string>) => void }) => (
    <button onClick={() => onSelectedNamesChange(new Set(revisions.map((r) => r.name)))}>Select revisions {selectedNames.size}</button>
  ),
}));
beforeAll(async () => { await i18n.changeLanguage("en-US"); });
beforeEach(() => {
  mocks.getRevision.mockImplementation(async ({ name }: { name: string }) => revisions.find((revision) => revision.name === name));
});
afterEach(() => { cleanup(); vi.clearAllMocks(); for (const revision of revisions) revision.type = Revision_Type.VERSIONED; });

test.each(deleteSurfaces)("$surface shows one failure alert and retries only failed revisions", async ({ type }) => {
  for (const revision of revisions) revision.type = type;
  mocks.deleteRevision.mockImplementation(async (name: string) => { if (name.endsWith("/2")) throw new Error("Delete failed"); });
  render(<DatabaseRevisionPanel database={{ name: "instances/i/databases/db", project: "projects/p" } as Database} />);
  fireEvent.click(screen.getByRole("button", { name: "Select revisions 0" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await screen.findByText("Delete failed");
  const alert = screen.getByRole("alert");
  expect(alert).toHaveClass("bg-error/10", "border-error/40");
  if (type === Revision_Type.VERSIONED) {
    expect(alert.previousElementSibling).toHaveClass("mb-4");
    expect(alert.nextElementSibling).toHaveClass("mt-4");
  }
  expect(screen.queryByRole("button", { name: "Verify" })).toBeNull();
  expect(screen.getByRole("button", { name: "Select revisions 1", hidden: true })).toBeDefined();
  mocks.deleteRevision.mockResolvedValue(undefined);
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Delete" })).toBeNull());
  expect(mocks.deleteRevision.mock.calls.map(([name]) => name)).toEqual([revisions[0].name, revisions[1].name, revisions[1].name]);
});

test("non-versioned revision removal is contextual and sends no request before confirmation", async () => {
  for (const revision of revisions) revision.type = Revision_Type.DECLARATIVE;
  mocks.deleteRevision.mockResolvedValue(undefined);
  render(<DatabaseRevisionPanel database={{ name: "instances/i/databases/db", project: "projects/p" } as Database} />);
  fireEvent.click(screen.getByRole("button", { name: "Select revisions 0" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(mocks.deleteRevision).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(mocks.deleteRevision).toHaveBeenCalledTimes(2));
});

test("reconciles a deleted revision after response loss through an uncached database-scoped read", async () => {
  mocks.deleteRevision.mockRejectedValue(new Error("Response lost"));
  mocks.getRevision.mockImplementation(async ({ name }: { name: string }) => {
    if (name === revisions[0].name) return create(RevisionSchema, { ...revisions[0], deleteTime: create(TimestampSchema, { seconds: 1n }) });
    throw new ConnectError("Revision no longer exists", Code.NotFound);
  });
  render(<DatabaseRevisionPanel database={{ name: "instances/i/databases/db", project: "projects/p" } as Database} />);
  fireEvent.click(screen.getByRole("button", { name: "Select revisions 0" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(mocks.getRevision.mock.calls.map(([request]) => request.name)).toEqual(revisions.map((revision) => revision.name));
  expect(screen.getByRole("button", { name: "Select revisions 0" })).toBeDefined();
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
});

test.each(deleteSurfaces)("$surface keeps Verify inside one warning and locks Delete even after reopening", async ({ type }) => {
  for (const revision of revisions) revision.type = type;
  mocks.deleteRevision.mockRejectedValue(new Error("Response lost"));
  mocks.getRevision.mockRejectedValue(new ConnectError("Read unavailable", Code.Unavailable));
  render(<DatabaseRevisionPanel database={{ name: "instances/i/databases/db", project: "projects/p" } as Database} />);
  fireEvent.click(screen.getByRole("button", { name: "Select revisions 0" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  const verify = await screen.findByRole("button", { name: "Verify" });
  const warning = screen.getByRole("alert");
  expect(warning).toHaveClass("bg-warning/10", "text-main");
  expect(warning).toHaveTextContent("The delete outcome could not be verified.");
  expect(
    warning.querySelector('[data-slot="alert-footer"] [data-slot="alert-actions"]')
  ).toContainElement(verify);
  await waitFor(() => expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled());
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled();
  mocks.getRevision.mockResolvedValueOnce(create(RevisionSchema, { ...revisions[0], deleteTime: create(TimestampSchema, { seconds: 1n }) })).mockResolvedValueOnce(revisions[1]);
  fireEvent.click(screen.getByRole("button", { name: "Verify" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Delete" })).toBeEnabled());
  expect(screen.queryByRole("alert")).toBeNull();
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
  mocks.deleteRevision.mockResolvedValue(undefined);
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Delete" })).toBeNull());
  expect(mocks.deleteRevision.mock.calls.map(([name]) => name)).toEqual([revisions[0].name, revisions[1].name, revisions[1].name]);
});
