import type { PlanCheckDisplay } from "@/lib/plan/check";
import { useAppStore } from "@/stores/app";
import { engineNameV1 } from "@/utils/v1/instance";

// The engine named when no database got a SQL review: one engine by name, or
// none when the databases span several or have not loaded.
export function useNotReviewedEngine(targets: string[]): string | undefined {
  const databasesByName = useAppStore((s) => s.databasesByName);
  const engines = new Set(
    targets.map((target) => databasesByName[target]?.instanceResource?.engine)
  );
  if (engines.size !== 1) return undefined;
  const [engine] = engines;
  return engine === undefined ? undefined : engineNameV1(engine) || undefined;
}

// The review covered no database and found nothing.
export const planCheckUnsupported = (display: PlanCheckDisplay): boolean =>
  display.state === "done" &&
  display.p0 + display.p1 === 0 &&
  display.notReviewed.length > 0 &&
  display.clean.length === 0;
