import { create as createProto } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { chunk, uniq } from "lodash-es";
import { userServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { userNamePrefix } from "@/lib/resourceName";
import { extractUserEmail } from "@/stores/modules/v1/common";
import {
  AccountType,
  allUsersUser,
  getAccountTypeByEmail,
  isValidProjectName,
  isValidUserName,
  unknownUser,
  userBindingPrefix,
} from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  CreateUserRequestSchema,
  DeleteUserRequestSchema,
  GetUserRequestSchema,
  ListUsersRequestSchema,
  UndeleteUserRequestSchema,
  UpdateEmailRequestSchema,
  UpdateUserRequestSchema,
} from "@/types/proto-es/v1/user_service_pb";
import { celString, celStringList } from "@/utils/v1/celLiteral";
import { ensureUserFullName } from "@/utils/v1/user";
import type { AppSliceCreator, UserFilter, UserSlice } from "./types";
import { callOptions, listCallOptions } from "./utils";

const UNKNOWN_PROJECT_NAME_LEGACY = "projects/-";

// How many emails one list filter holds. The server refuses a filter over
// 100,000 characters, which 200 emails of the longest kind stay under.
const LIST_EMAILS_MAX = 200;

// The user service does not serve a service account's or workload identity's
// email. Creators and approvers carry such emails under `users/`.
const isServedByUserService = (name: string) =>
  getAccountTypeByEmail(extractUserEmail(name)) === AccountType.USER;

export const buildUserFilter = (params: UserFilter) => {
  const filter = [];
  const search = params.query?.trim()?.toLowerCase();
  if (search) {
    const value = celString(search);
    filter.push(`(name.contains(${value}) || email.contains(${value}))`);
  }
  if (
    isValidProjectName(params.project) &&
    params.project !== UNKNOWN_PROJECT_NAME_LEGACY
  ) {
    filter.push(`project == ${celString(params.project)}`);
  }
  if (params.state === State.DELETED) {
    filter.push(`state == ${celString(State[params.state])}`);
  }
  return filter.join(" && ");
};

export const createUserSlice: AppSliceCreator<UserSlice> = (set, get) => {
  return {
    usersByName: { [allUsersUser().name]: allUsersUser() },
    userRequests: {},

    listUsers: async (params) => {
      if (!get().hasWorkspacePermission("bb.users.list")) {
        return { users: [], nextPageToken: "" };
      }
      const response = await userServiceClientConnect.listUsers(
        createProto(ListUsersRequestSchema, {
          pageSize: params.pageSize,
          pageToken: params.pageToken,
          filter: buildUserFilter(params.filter ?? {}),
          showDeleted:
            params.showDeleted ?? params.filter?.state === State.DELETED,
        }),
        listCallOptions(params.report)
      );
      set((state) => ({
        usersByName: {
          ...state.usersByName,
          ...Object.fromEntries(
            response.users.map((user) => [user.name, user])
          ),
        },
      }));
      return { users: response.users, nextPageToken: response.nextPageToken };
    },

    fetchUser: async (name, silent = false) => {
      const validName = ensureUserFullName(name);
      const existing = get().usersByName[validName];
      if (existing) return existing;
      if (!isServedByUserService(validName)) return undefined;
      const pending = get().userRequests[validName];
      if (pending) return pending;

      const request = userServiceClientConnect
        .getUser(createProto(GetUserRequestSchema, { name: validName }), {
          contextValues: createContextValues().set(silentContextKey, silent),
        })
        .then((user) => {
          set((state) => {
            const { [validName]: _, ...userRequests } = state.userRequests;
            return {
              usersByName: { ...state.usersByName, [user.name]: user },
              userRequests,
            };
          });
          return user;
        })
        .catch(() => {
          set((state) => {
            const { [validName]: _, ...userRequests } = state.userRequests;
            return { userRequests };
          });
          return undefined;
        });
      set((state) => ({
        userRequests: { ...state.userRequests, [validName]: request },
      }));
      return request;
    },

    batchGetOrFetchUsers: async (names) => {
      const validNames = uniq(names).filter(
        (name) =>
          Boolean(name) &&
          (name.startsWith(userNamePrefix) ||
            name.startsWith(userBindingPrefix))
      );
      const missing = validNames
        .filter(
          (name) =>
            isServedByUserService(name) &&
            get().getUserByIdentifier(name) === undefined
        )
        .map((name) => ensureUserFullName(name));

      if (missing.length > 0) {
        // List, not BatchGetUsers: an IAM policy can hold an email with no
        // account, and one such name fails that whole call. A chunk that fails
        // leaves its users unknown.
        const results = await Promise.allSettled(
          chunk(missing, LIST_EMAILS_MAX).map((part) =>
            userServiceClientConnect.listUsers(
              createProto(ListUsersRequestSchema, {
                filter: `email in ${celStringList(part.map(extractUserEmail))}`,
                pageSize: part.length,
                showDeleted: true,
              }),
              {
                contextValues: createContextValues().set(
                  silentContextKey,
                  true
                ),
              }
            )
          )
        );
        const found = results.flatMap((result) =>
          result.status === "fulfilled" ? result.value.users : []
        );
        if (found.length > 0) {
          set((state) => ({
            usersByName: {
              ...state.usersByName,
              ...Object.fromEntries(found.map((user) => [user.name, user])),
            },
          }));
        }
      }

      return validNames.map(
        (name) => get().getUserByIdentifier(name) ?? unknownUser(name)
      );
    },

    getOrFetchUserByIdentifier: async ({
      identifier,
      silent = true,
      fallback = true,
    }) => {
      const user = get().getUserByIdentifier(identifier);
      if (user) return user;

      const fullname = ensureUserFullName(identifier);
      if (!isValidUserName(fullname)) {
        return unknownUser();
      }
      const fetched = await get().fetchUser(fullname, silent);
      return fetched ?? unknownUser(fallback ? fullname : "");
    },

    getUserByIdentifier: (identifier) => {
      if (!identifier) return undefined;
      const id = extractUserEmail(identifier);
      // Direct map hit first: `user.name` is `users/{email}`, so the common
      // email-shaped lookup needs no scan over the cache.
      const direct = get().usersByName[`${userNamePrefix}${id}`];
      if (direct) return direct;
      if (Number.isNaN(Number(id))) {
        return Object.values(get().usersByName).find(
          (user) => user.email === id
        );
      }
      return undefined;
    },

    createUser: async (user) => {
      const response = await userServiceClientConnect.createUser(
        createProto(CreateUserRequestSchema, { user })
      );
      set((state) => ({
        usersByName: { ...state.usersByName, [response.name]: response },
      }));
      await get()
        .refreshServerInfo()
        .catch(() => undefined);
      return response;
    },

    updateUser: async (request, report) => {
      const name = request.user?.name || "";
      if (!request.allowMissing) {
        const originData = await get().getOrFetchUserByIdentifier({
          identifier: name,
          fallback: false,
        });
        if (!isValidUserName(originData.name)) {
          throw new Error(`user with name ${name} not found`);
        }
      }

      const response = await userServiceClientConnect.updateUser(
        createProto(UpdateUserRequestSchema, {
          user: request.user,
          updateMask: request.updateMask,
          allowMissing: request.allowMissing,
        }),
        callOptions(report)
      );
      set((state) => ({
        usersByName: { ...state.usersByName, [response.name]: response },
        currentUser:
          state.currentUser?.name === response.name
            ? response
            : state.currentUser,
      }));
      return response;
    },

    updateEmail: async (oldEmail, newEmail) => {
      const originData = await get().getOrFetchUserByIdentifier({
        identifier: oldEmail,
        fallback: false,
      });
      if (!isValidUserName(originData.name)) {
        throw new Error(`user with email ${oldEmail} not found`);
      }

      const oldName = originData.name;
      const response = await userServiceClientConnect.updateEmail(
        createProto(UpdateEmailRequestSchema, {
          name: ensureUserFullName(oldEmail),
          email: newEmail,
        })
      );
      set((state) => {
        const usersByName = { ...state.usersByName };
        if (oldName !== response.name) {
          delete usersByName[oldName];
        }
        usersByName[response.name] = response;
        return {
          usersByName,
          currentUser:
            state.currentUser?.name === oldName ? response : state.currentUser,
        };
      });
      return response;
    },

    archiveUser: async (name) => {
      const validName = ensureUserFullName(name);
      await userServiceClientConnect.deleteUser(
        createProto(DeleteUserRequestSchema, { name: validName })
      );
      set((state) => {
        const cached = state.usersByName[validName];
        if (!cached) return {};
        return {
          usersByName: {
            ...state.usersByName,
            [validName]: { ...cached, state: State.DELETED },
          },
        };
      });
      await get()
        .refreshServerInfo()
        .catch(() => undefined);
    },

    restoreUser: async (name) => {
      const response = await userServiceClientConnect.undeleteUser(
        createProto(UndeleteUserRequestSchema, {
          name: ensureUserFullName(name),
        })
      );
      set((state) => ({
        usersByName: { ...state.usersByName, [response.name]: response },
      }));
      await get()
        .refreshServerInfo()
        .catch(() => undefined);
      return response;
    },
  };
};
