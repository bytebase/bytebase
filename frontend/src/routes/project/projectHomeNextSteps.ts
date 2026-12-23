import {
  getProjectSetupSteps,
  type ProjectSetupState,
  type ResourceAvailability,
} from "@/lib/projectSetup";

export type { ResourceAvailability } from "@/lib/projectSetup";

export type ProjectHomeNextStep =
  | "connect"
  | "transferDatabases"
  | "createDatabase"
  | "members";

export type ProjectHomeNextStepInput = ProjectSetupState & {
  database: ResourceAvailability;
  change: "loading" | "not-started" | "proposed" | "rolled-out" | "unknown";
  membership: "unknown" | "solo" | "has-collaborators";
  canManageMembers: boolean;
};

export function getProjectHomeNextSteps(
  input: ProjectHomeNextStepInput
): ProjectHomeNextStep[] {
  if (
    input.isDefault ||
    input.change === "rolled-out" ||
    input.database === "loading" ||
    (input.database === "present" && input.change === "loading")
  ) {
    return [];
  }

  const steps: ProjectHomeNextStep[] = [];
  if (input.database === "empty") {
    steps.push(...getProjectSetupSteps(input));
  }

  if (input.membership === "solo" && input.canManageMembers) {
    steps.push("members");
  }
  return steps;
}
