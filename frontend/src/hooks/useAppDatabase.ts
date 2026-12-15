import { useEffect, useMemo } from "react";
import { useAppStore } from "@/stores/app";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";

/**
 * Reactively reads a database from the Zustand app store, self-fetching when
 * the current route hasn't preloaded it (the SQL editor route does not mount
 * the dashboard shells that hydrate the app store). Returns the
 * `unknownDatabase` fallback so callers can read `.project` /
 * `.instanceResource` without null checks.
 */
export const useAppDatabase = (name: string): Database => {
  const getDatabaseByName = useAppStore((s) => s.getDatabaseByName);
  const getOrFetchDatabaseByName = useAppStore(
    (s) => s.getOrFetchDatabaseByName
  );
  // Subscribe to the specific cache entry so the value recomputes once the
  // database resolves. Selecting the raw entry keeps the snapshot stable for
  // `useSyncExternalStore`.
  const cached = useAppStore((s) => s.databasesByName[name]);
  const staleActivation = useAppStore((s) => s.staleActivation);
  useEffect(() => {
    if (isValidDatabaseName(name)) {
      void getOrFetchDatabaseByName(name);
    }
  }, [getOrFetchDatabaseByName, name, staleActivation]);
  return useMemo(
    () => getDatabaseByName(name),
    [getDatabaseByName, name, cached]
  );
};
