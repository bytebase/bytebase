import { create as createProto } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { releaseServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { isValidReleaseName } from "@/types";
import {
  GetReleaseRequestSchema,
  ListReleasesRequestSchema,
} from "@/types/proto-es/v1/release_service_pb";
import type { AppSliceCreator, ReleaseSlice } from "./types";

export const createReleaseSlice: AppSliceCreator<ReleaseSlice> = (
  set,
  get
) => ({
  releasesByName: {},
  releaseRequests: {},

  listReleasesByProject: async (project, pagination, showDeleted, filter) => {
    const response = await releaseServiceClientConnect.listReleases(
      createProto(ListReleasesRequestSchema, {
        parent: project,
        pageSize: pagination?.pageSize,
        pageToken: pagination?.pageToken ?? "",
        showDeleted: Boolean(showDeleted),
        filter: filter ?? "",
      })
    );
    set((state) => ({
      releasesByName: {
        ...state.releasesByName,
        ...Object.fromEntries(
          response.releases.map((release) => [release.name, release])
        ),
      },
    }));
    return {
      releases: response.releases,
      nextPageToken: response.nextPageToken,
    };
  },

  fetchRelease: async (name, silent = false) => {
    if (!isValidReleaseName(name)) return undefined;
    const existing = get().releasesByName[name];
    if (existing) return existing;
    const pending = get().releaseRequests[name];
    if (pending) return pending;

    const request = releaseServiceClientConnect
      .getRelease(createProto(GetReleaseRequestSchema, { name }), {
        contextValues: createContextValues().set(silentContextKey, silent),
      })
      .then((release) => {
        set((state) => {
          const { [name]: _, ...releaseRequests } = state.releaseRequests;
          return {
            releasesByName: {
              ...state.releasesByName,
              [release.name]: release,
            },
            releaseRequests,
          };
        });
        return release;
      })
      .catch((error) => {
        set((state) => {
          const { [name]: _, ...releaseRequests } = state.releaseRequests;
          return { releaseRequests };
        });
        throw error;
      });
    set((state) => ({
      releaseRequests: { ...state.releaseRequests, [name]: request },
    }));
    return request;
  },

  getReleaseByName: (name) => get().releasesByName[name],
});
