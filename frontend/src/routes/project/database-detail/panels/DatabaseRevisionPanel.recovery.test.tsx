import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { Revision_Type, RevisionSchema } from "@/types/proto-es/v1/revision_service_pb";
import { DatabaseRevisionPanel } from "./DatabaseRevisionPanel";

const state = vi.hoisted(() => ({
  deleteRevision: vi.fn(),
  listRevisionsByDatabase: vi.fn(),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (s: typeof state) => unknown) => selector(state),
}));
vi.mock("@/hooks/useSessionPageSize", () => ({
  getPageSizeOptions: () => [1, 50],
  useSessionPageSize: () => [1, vi.fn()],
}));
vi.mock("@/app/router", () => ({ router: { push: vi.fn() } }));
vi.mock("@/api", () => ({ revisionServiceClientConnect: {} }));
vi.mock("../revision/ImportRevisionSheet", () => ({ ImportRevisionSheet: () => null }));
vi.mock("@/components/HumanizeTs", () => ({ HumanizeTs: () => null }));
vi.mock("@/utils/v1/revision", () => ({ getRevisionType: () => "Versioned", revisionLink: () => "/" }));

afterEach(cleanup);

test("deleting the last loaded revision waits for replacement rows and retries only the read", async () => {
  await i18n.changeLanguage("en-US");
  const database = create(DatabaseSchema$, { name: "instances/i/databases/db", project: "projects/p" });
  const revision = (version: string) => create(RevisionSchema, {
    name: `${database.name}/revisions/${version}`,
    version,
    type: Revision_Type.VERSIONED,
  });
  let rejectRefresh!: (error: Error) => void;
  state.listRevisionsByDatabase
    .mockResolvedValueOnce({ revisions: [revision("v1")], nextPageToken: "more" })
    .mockImplementationOnce(() => new Promise((_, reject) => { rejectRefresh = reject; }))
    .mockResolvedValueOnce({ revisions: [revision("v2")], nextPageToken: "" });
  state.deleteRevision.mockResolvedValue(undefined);
  render(<DatabaseRevisionPanel database={database} />);
  await screen.findByText("v1");
  fireEvent.click(screen.getAllByRole("checkbox")[0]);
  fireEvent.click(screen.getByRole("button", { name: "Delete (1)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(state.listRevisionsByDatabase).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(screen.queryByText("No revisions found.")).toBeNull();
  expect(screen.queryByText("v1")).toBeNull();
  await act(async () => rejectRefresh(new Error("offline")));
  expect(screen.queryByText("No revisions found.")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByText("v2");
  expect(state.deleteRevision).toHaveBeenCalledTimes(1);
});
