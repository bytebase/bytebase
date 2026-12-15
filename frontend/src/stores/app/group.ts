import { create as createProto } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { uniq } from "lodash-es";
import { groupServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { isValidProjectName } from "@/lib/resourceName";
import type { Group } from "@/types/proto-es/v1/group_service_pb";
import {
  BatchGetGroupsRequestSchema,
  CreateGroupRequestSchema,
  DeleteGroupRequestSchema,
  GetGroupRequestSchema,
  ListGroupsRequestSchema,
  UpdateGroupRequestSchema,
} from "@/types/proto-es/v1/group_service_pb";
import { celString } from "@/utils/v1/celLiteral";
import type { AppSliceCreator, GroupFilter, GroupSlice } from "./types";
import { callOptions, isMissingOrForbidden, toError } from "./utils";

const groupNamePrefix = "groups/";

export const extractGroupEmail = (emailResource: string) => {
  const matches = emailResource.match(/^(?:group:|groups\/)(.+)$/);
  return matches?.[1] ?? emailResource;
};

export const ensureGroupIdentifier = (id: string) => {
  const email = extractGroupEmail(id);
  return `${groupNamePrefix}${email}`;
};

export const buildGroupFilter = (params: GroupFilter) => {
  const filter = [];
  const search = params.query?.trim()?.toLowerCase();
  if (search) {
    const value = celString(search);
    filter.push(`(title.contains(${value}) || email.contains(${value}))`);
  }
  if (isValidProjectName(params.project)) {
    filter.push(`project == ${celString(params.project)}`);
  }
  return filter.join(" && ");
};

export const createGroupSlice: AppSliceCreator<GroupSlice> = (set, get) => ({
  groupsByName: {},
  groupRequests: {},
  groupErrorsByName: {},

  listGroups: async ({ pageSize, pageToken, filter }) => {
    if (!get().hasWorkspacePermission("bb.groups.list")) {
      return { groups: [], nextPageToken: "" };
    }
    const response = await groupServiceClientConnect.listGroups(
      createProto(ListGroupsRequestSchema, {
        pageSize,
        pageToken,
        filter: buildGroupFilter(filter ?? {}),
      }),
      { contextValues: createContextValues().set(silentContextKey, true) }
    );
    set((state) => ({
      groupsByName: {
        ...state.groupsByName,
        ...Object.fromEntries(
          response.groups.map((group) => [group.name, group])
        ),
      },
    }));
    return { groups: response.groups, nextPageToken: response.nextPageToken };
  },

  batchFetchGroups: async (names) => {
    const validNames = uniq(names).filter(Boolean).map(ensureGroupIdentifier);
    if (validNames.length === 0) return [];
    try {
      const response = await groupServiceClientConnect.batchGetGroups(
        createProto(BatchGetGroupsRequestSchema, { names: validNames }),
        { contextValues: createContextValues().set(silentContextKey, true) }
      );
      set((state) => ({
        groupsByName: {
          ...state.groupsByName,
          ...Object.fromEntries(
            response.groups.map((group) => [group.name, group])
          ),
        },
      }));
      return response.groups;
    } catch (error) {
      if (!isMissingOrForbidden(error)) throw error;
      // Batch is all-or-nothing; refetch per name so one stale name isn't fatal.
      // Calls GetGroup directly rather than fetchGroup, whose workspace
      // bb.groups.get guard would skip a group the caller reads as its member.
      const settled = await Promise.allSettled(
        validNames.map((name) =>
          groupServiceClientConnect.getGroup(
            createProto(GetGroupRequestSchema, { name }),
            { contextValues: createContextValues().set(silentContextKey, true) }
          )
        )
      );
      const groups = settled.flatMap((result) =>
        result.status === "fulfilled" ? [result.value] : []
      );
      // Record what did not come back, the way fetchGroup does. A rejection
      // here is one group missing from an already degraded view, not a reason
      // to discard the ones that did resolve.
      set((state) => ({
        groupsByName: {
          ...state.groupsByName,
          ...Object.fromEntries(groups.map((group) => [group.name, group])),
        },
        groupErrorsByName: settled.reduce(
          (errors, result, index) =>
            result.status === "rejected"
              ? { ...errors, [validNames[index]]: toError(result.reason) }
              : errors,
          state.groupErrorsByName
        ),
      }));
      return groups;
    }
  },

  batchGetOrFetchGroups: async (names) => {
    const validNames = uniq(names).filter(Boolean).map(ensureGroupIdentifier);
    const missing = validNames.filter((name) => !get().groupsByName[name]);
    if (missing.length > 0) {
      await get().batchFetchGroups(missing);
    }
    return validNames.map((name) => get().groupsByName[name]);
  },

  fetchGroup: async (id) => {
    if (!get().hasWorkspacePermission("bb.groups.get")) return undefined;
    const name = ensureGroupIdentifier(id);
    const existing = get().groupsByName[name];
    if (existing) return existing;
    const pending = get().groupRequests[name];
    if (pending) return pending;

    const request = groupServiceClientConnect
      .getGroup(createProto(GetGroupRequestSchema, { name }), {
        contextValues: createContextValues().set(silentContextKey, true),
      })
      .then((group: Group) => {
        set((state) => {
          const { [name]: _, ...groupRequests } = state.groupRequests;
          return {
            groupsByName: { ...state.groupsByName, [group.name]: group },
            groupErrorsByName: {
              ...state.groupErrorsByName,
              [name]: undefined,
            },
            groupRequests,
          };
        });
        return group;
      })
      .catch((error) => {
        set((state) => {
          const { [name]: _, ...groupRequests } = state.groupRequests;
          return {
            groupErrorsByName: {
              ...state.groupErrorsByName,
              [name]: toError(error),
            },
            groupRequests,
          };
        });
        return undefined;
      });
    set((state) => ({
      groupRequests: { ...state.groupRequests, [name]: request },
    }));
    return request;
  },

  getGroupByIdentifier: (id) => get().groupsByName[ensureGroupIdentifier(id)],

  createGroup: async (group) => {
    const response = await groupServiceClientConnect.createGroup(
      createProto(CreateGroupRequestSchema, {
        group,
        groupEmail: extractGroupEmail(group.name),
      })
    );
    set((state) => ({
      groupsByName: { ...state.groupsByName, [response.name]: response },
    }));
    return response;
  },

  updateGroup: async (group) => {
    const response = await groupServiceClientConnect.updateGroup(
      createProto(UpdateGroupRequestSchema, {
        group,
        updateMask: { paths: ["title", "description", "members"] },
        allowMissing: false,
      })
    );
    set((state) => ({
      groupsByName: { ...state.groupsByName, [response.name]: response },
    }));
    return response;
  },

  deleteGroup: async (name, report) => {
    await groupServiceClientConnect.deleteGroup(
      createProto(DeleteGroupRequestSchema, { name }),
      callOptions(report)
    );
    set((state) => {
      const { [name]: _, ...groupsByName } = state.groupsByName;
      return { groupsByName };
    });
  },
});
