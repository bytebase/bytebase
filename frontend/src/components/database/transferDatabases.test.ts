import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { skipErrorNotificationContextKey } from "@/api/context-key";
import { DatabaseSchema$ as DatabaseSchema } from "@/types/proto-es/v1/database_service_pb";
import { transferDatabasesToProject } from "./transferDatabases";

const mocks = vi.hoisted(() => ({
  getDatabase: vi.fn(),
  listDatabases: vi.fn(),
  batchUpdateDatabases: vi.fn(),
}));
vi.mock("@/api", () => ({
  databaseServiceClientConnect: {
    getDatabase: mocks.getDatabase,
    listDatabases: mocks.listDatabases,
  },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({ batchUpdateDatabases: mocks.batchUpdateDatabases }),
  },
}));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));

const first = create(DatabaseSchema, {
  name: "instances/test/databases/first",
  project: "projects/source",
});
const second = create(DatabaseSchema, {
  name: "instances/test/databases/second",
  project: "projects/source",
});
const destination = "projects/destination";

beforeEach(() => vi.resetAllMocks());

describe("transferDatabasesToProject", () => {
  test("reads snapshotted targets and skips transfers already applied", async () => {
    mocks.getDatabase.mockImplementation(async ({ name }) =>
      name === first.name ? { ...first, project: destination } : second
    );
    mocks.batchUpdateDatabases.mockResolvedValue(undefined);
    await transferDatabasesToProject([first, second], destination);
    expect(mocks.getDatabase).toHaveBeenCalledTimes(2);
    expect(mocks.getDatabase.mock.calls[0][1]).toBeUndefined();
    expect(mocks.batchUpdateDatabases.mock.calls[0][1]).toBeUndefined();
    expect(
      mocks.batchUpdateDatabases.mock.calls[0][0].requests.map(
        (r: { database: { name: string } }) => r.database.name
      )
    ).toEqual([second.name]);
  });

  test("only delegates verification and update errors when the caller reports them", async () => {
    mocks.getDatabase.mockResolvedValue(first);
    await transferDatabasesToProject([first], destination, undefined, {
      byCaller: true,
    });
    expect(
      mocks.getDatabase.mock.calls[0][1].contextValues.get(
        skipErrorNotificationContextKey
      )
    ).toBe(true);
    expect(mocks.batchUpdateDatabases.mock.calls[0][1]).toEqual({
      byCaller: true,
    });
  });

  test("does not replay partial success after a failed batch", async () => {
    let applied = false;
    mocks.getDatabase.mockImplementation(async ({ name }) =>
      name === first.name
        ? { ...first, project: applied ? destination : first.project }
        : second
    );
    mocks.batchUpdateDatabases
      .mockImplementationOnce(async () => {
        applied = true;
        throw new Error("lost response");
      })
      .mockResolvedValueOnce(undefined);
    await expect(
      transferDatabasesToProject([first, second], destination)
    ).rejects.toThrow("lost response");
    await transferDatabasesToProject([first, second], destination);
    expect(
      mocks.batchUpdateDatabases.mock.calls[1][0].requests.map(
        (r: { database: { name: string } }) => r.database.name
      )
    ).toEqual([second.name]);
  });

  test("blocks a source-scope change instead of silently transferring a different scope", async () => {
    mocks.getDatabase.mockResolvedValue({
      ...first,
      project: "projects/other",
    });
    await expect(
      transferDatabasesToProject([first], destination)
    ).rejects.toThrow();
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not write when any target cannot be verified", async () => {
    mocks.getDatabase.mockRejectedValue(new Error("unverified"));
    await expect(
      transferDatabasesToProject([first, second], destination)
    ).rejects.toThrow("unverified");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not submit an empty batch when all transfers already succeeded", async () => {
    mocks.getDatabase.mockResolvedValue({ ...first, project: destination });
    await transferDatabasesToProject([first], destination);
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });
});

describe("workspace transfer verification", () => {
  const workspace = "workspaces/test";

  beforeEach(() => {
    mocks.getDatabase.mockRejectedValue(
      new ConnectError("Database get is not granted", Code.PermissionDenied)
    );
  });

  test("transfers with list/update permission without requiring database get", async () => {
    mocks.listDatabases.mockResolvedValue({
      databases: [first],
      nextPageToken: "",
    });
    await transferDatabasesToProject([first], destination, workspace);

    expect(mocks.getDatabase).not.toHaveBeenCalled();
    expect(mocks.listDatabases).toHaveBeenCalledWith(
      expect.objectContaining({
        parent: workspace,
        filter: 'instance == "instances/test" && name.contains("first")',
      }),
      undefined
    );
    expect(
      mocks.batchUpdateDatabases.mock.calls[0][0].requests.map(
        (request: { database: { name: string; project: string } }) =>
          request.database
      )
    ).toEqual([
      expect.objectContaining({ name: first.name, project: destination }),
    ]);
  });

  test("rechecks partial transfers through the same workspace list scope", async () => {
    let applied = false;
    mocks.listDatabases.mockImplementation(async ({ filter }) => ({
      databases: [
        filter.includes('"first"')
          ? { ...first, project: applied ? destination : first.project }
          : second,
      ],
      nextPageToken: "",
    }));
    mocks.batchUpdateDatabases
      .mockImplementationOnce(async () => {
        applied = true;
        throw new Error("lost response");
      })
      .mockResolvedValueOnce(undefined);

    await expect(
      transferDatabasesToProject([first, second], destination, workspace)
    ).rejects.toThrow("lost response");
    await transferDatabasesToProject([first, second], destination, workspace);

    expect(mocks.getDatabase).not.toHaveBeenCalled();
    expect(
      mocks.listDatabases.mock.calls.every(
        ([request]) => request.parent === workspace
      )
    ).toBe(true);
    expect(
      mocks.batchUpdateDatabases.mock.calls[1][0].requests.map(
        (request: { database: { name: string } }) => request.database.name
      )
    ).toEqual([second.name]);
  });

  test("follows continuation tokens until the exact canonical target is found", async () => {
    mocks.listDatabases
      .mockResolvedValueOnce({
        databases: [{ ...first, name: `${first.name}-copy` }],
        nextPageToken: "next-page",
      })
      .mockResolvedValueOnce({ databases: [], nextPageToken: "last-page" })
      .mockResolvedValueOnce({ databases: [first], nextPageToken: "" });

    await transferDatabasesToProject([first], destination, workspace);

    expect(
      mocks.listDatabases.mock.calls.map(([request]) => request.pageToken)
    ).toEqual(["", "next-page", "last-page"]);
    const firstRequest = mocks.listDatabases.mock.calls[0][0];
    for (const [request] of mocks.listDatabases.mock.calls) {
      expect(request).toEqual({
        ...firstRequest,
        pageToken: request.pageToken,
      });
    }
    expect(mocks.batchUpdateDatabases).toHaveBeenCalledOnce();
  });

  test("does not write when a later verification page fails", async () => {
    mocks.listDatabases
      .mockResolvedValueOnce({ databases: [], nextPageToken: "next-page" })
      .mockRejectedValueOnce(
        new ConnectError("List unavailable", Code.Unavailable)
      );

    await expect(
      transferDatabasesToProject([first], destination, workspace)
    ).rejects.toThrow("List unavailable");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
    expect(mocks.getDatabase).not.toHaveBeenCalled();
  });

  test.each([
    { databases: [] },
    { databases: [{ ...first, name: `${first.name}-copy` }] },
    { databases: [{ ...first, name: "instances/other/databases/first" }] },
    {
      databases: [
        { ...first, name: "projects/source/instances/test/databases/first" },
      ],
    },
    { databases: [{ ...first, name: "instances/test/databases/FIRST" }] },
  ])(
    "rejects missing or non-identical list results: $databases",
    async ({ databases }) => {
      mocks.listDatabases.mockResolvedValue({ databases, nextPageToken: "" });
      await expect(
        transferDatabasesToProject([first], destination, workspace)
      ).rejects.toThrow("database.transfer-source-changed");
      expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
    }
  );

  test("blocks a changed source owner before submitting any reviewed target", async () => {
    mocks.listDatabases.mockImplementation(async ({ filter }) => ({
      databases: [
        filter.includes('"first"')
          ? first
          : { ...second, project: "projects/other" },
      ],
      nextPageToken: "",
    }));
    await expect(
      transferDatabasesToProject([first, second], destination, workspace)
    ).rejects.toThrow("database.transfer-source-changed");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test.each([
    "instances/test/databases/first/extra",
    "prefix/instances/test/databases/first",
    "not-a-database",
  ])("rejects a non-canonical reviewed name: %s", async (name) => {
    await expect(
      transferDatabasesToProject([{ ...first, name }], destination, workspace)
    ).rejects.toThrow("database.transfer-source-changed");
    expect(mocks.listDatabases).not.toHaveBeenCalled();
    expect(mocks.getDatabase).not.toHaveBeenCalled();
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not fall back to a stale snapshot when listing is denied", async () => {
    mocks.listDatabases.mockRejectedValue(
      new ConnectError("List denied", Code.PermissionDenied)
    );
    await expect(
      transferDatabasesToProject([first], destination, workspace)
    ).rejects.toThrow("List denied");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
    expect(mocks.getDatabase).not.toHaveBeenCalled();
  });

  test("does not submit an empty update after verifying an already completed transfer", async () => {
    mocks.listDatabases.mockResolvedValue({
      databases: [{ ...first, project: destination }],
      nextPageToken: "",
    });
    await transferDatabasesToProject([first], destination, workspace);
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("escapes the database name in the list filter without changing its identity", async () => {
    const database = {
      ...first,
      name: 'instances/test/databases/report"\\draft\n',
    };
    mocks.listDatabases.mockResolvedValue({
      databases: [database],
      nextPageToken: "",
    });
    await transferDatabasesToProject([database], destination, workspace);
    expect(mocks.listDatabases).toHaveBeenCalledWith(
      expect.objectContaining({
        filter:
          'instance == "instances/test" && name.contains("report\\\"\\\\draft\\n")',
      }),
      undefined
    );
    expect(
      mocks.batchUpdateDatabases.mock.calls[0][0].requests[0].database.name
    ).toBe(database.name);
  });
});
