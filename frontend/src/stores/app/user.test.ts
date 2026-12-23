// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import { extractUserEmail } from "@/stores/modules/v1/common";
import {
  type ListUsersRequest,
  UserSchema,
} from "@/types/proto-es/v1/user_service_pb";
import { buildUserFilter, createUserSlice } from "./user";

const mocks = vi.hoisted(() => ({
  listUsers: vi.fn(),
  getUser: vi.fn(),
}));
vi.mock("@/api", () => ({
  userServiceClientConnect: mocks,
}));

const QUOTED = 'SELECT * FROM "users"';
const ESCAPED = 'SELECT * FROM \\"users\\"';

describe("buildUserFilter", () => {
  test("escapes a quote in the free-text query", () => {
    const filter = buildUserFilter({ query: QUOTED }).toLowerCase();
    expect(filter).not.toContain(QUOTED.toLowerCase());
    expect(filter).toContain(ESCAPED.toLowerCase());
  });
});

describe("fetching users", () => {
  const person = create(UserSchema, {
    name: "users/alice@example.com",
    email: "alice@example.com",
    title: "Alice",
  });
  const serviceAccount = "users/deploy@service.bytebase.com";
  const workloadIdentity = "users/ci@workload.bytebase.com";

  const createStore = () => {
    const state: Record<string, unknown> = {};
    const set = (updater: unknown) => {
      Object.assign(
        state,
        typeof updater === "function" ? updater(state) : updater
      );
    };
    Object.assign(
      state,
      createUserSlice(set as never, (() => state) as never, {} as never)
    );
    return state as ReturnType<typeof createUserSlice>;
  };

  const names = (count: number) =>
    Array.from({ length: count }, (_, i) => `users/user${i}@example.com`);
  const accounts = new Map([[person.name, person]]);
  // Answers like the server: the accounts that exist, and nothing about the rest.
  const serve = (existing: string[]) =>
    mocks.listUsers.mockImplementation(
      async ({ filter, pageSize }: ListUsersRequest) => ({
        users: existing
          .filter((name) => filter.includes(`"${extractUserEmail(name)}"`))
          .slice(0, pageSize)
          .map(
            (name) =>
              accounts.get(name) ??
              create(UserSchema, {
                name,
                email: extractUserEmail(name),
                title: `Account of ${name}`,
              })
          ),
      })
    );

  beforeEach(() => {
    vi.resetAllMocks();
  });

  test.each([
    { total: 36, absent: 0, requests: 1 },
    { total: 36, absent: 1, requests: 1 },
    { total: 36, absent: 36, requests: 1 },
    { total: 1000, absent: 1, requests: 5 },
  ])(
    "reads $total users with $absent absent in $requests requests",
    async ({ total, absent, requests }) => {
      serve(names(total).slice(absent));
      const store = createStore();

      const users = await store.batchGetOrFetchUsers(names(total));

      expect(users.map((user) => user.title)).toEqual(
        names(total).map((name, i) =>
          i < absent ? `user${i}` : `Account of ${name}`
        )
      );
      expect(mocks.listUsers).toHaveBeenCalledTimes(requests);
      expect(mocks.getUser).not.toHaveBeenCalled();
    }
  );

  test("a failed request leaves its users unknown and is not retried", async () => {
    serve(names(201));
    mocks.listUsers.mockRejectedValueOnce(
      new ConnectError("denied", Code.PermissionDenied)
    );
    const store = createStore();

    const users = await store.batchGetOrFetchUsers(names(201));

    expect(users[0].title).toBe("user0");
    expect(users[200].title).toBe(`Account of ${names(201)[200]}`);
    expect(mocks.listUsers).toHaveBeenCalledTimes(2);
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("a batch that names a service account still resolves the people in it", async () => {
    serve([person.name]);
    const store = createStore();

    const users = await store.batchGetOrFetchUsers([
      person.name,
      serviceAccount,
      workloadIdentity,
    ]);

    expect(mocks.listUsers).toHaveBeenCalledOnce();
    const [request, options] = mocks.listUsers.mock.calls[0];
    expect(request).toMatchObject({
      filter: 'email in ["alice@example.com"]',
      pageSize: 1,
      showDeleted: true,
    });
    expect(options.contextValues.get(silentContextKey)).toBe(true);
    expect(users.map((user) => user.title)).toEqual(["Alice", "deploy", "ci"]);
  });

  test("a batch of only service accounts sends nothing", async () => {
    const store = createStore();

    await store.batchGetOrFetchUsers([serviceAccount, workloadIdentity]);

    expect(mocks.listUsers).not.toHaveBeenCalled();
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("a single service account is not asked of the user service", async () => {
    const store = createStore();

    expect(await store.fetchUser(serviceAccount)).toBeUndefined();
    expect(
      (await store.getOrFetchUserByIdentifier({ identifier: workloadIdentity }))
        .email
    ).toBe("ci@workload.bytebase.com");
    expect(mocks.getUser).not.toHaveBeenCalled();
  });
});
