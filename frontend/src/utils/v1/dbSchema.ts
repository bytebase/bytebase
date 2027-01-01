import type {
  DependencyColumn,
  TriggerMetadata,
  ViewMetadata,
} from "@/types/proto-es/v1/database_service_pb";

export const keyForDependencyColumn = (dep: DependencyColumn): string => {
  return [dep.schema, dep.table, dep.column]
    .map((s) => encodeURIComponent(s))
    .join("/");
};

// What a trigger runs, under comments stating when it does. A trigger without a
// level has nothing to add: its body is all there is, or a whole CREATE TRIGGER.
export const triggerSource = (trigger: TriggerMetadata): string => {
  if (!trigger.level) {
    return trigger.body;
  }
  const header = [
    `${trigger.timing} ${trigger.event}`.trim(),
    trigger.referencing && `REFERENCING ${trigger.referencing}`,
    `FOR EACH ${trigger.level}`,
    trigger.condition && `WHEN (${trigger.condition})`,
    ...trigger.clauses,
    ...trigger.firingOrder,
    trigger.disabled
      ? "DISABLED"
      : trigger.enableMode && `ENABLE ${trigger.enableMode}`,
  ]
    .filter(Boolean)
    .join("\n")
    .split(/\r\n|\r|\n/)
    .map((line) => `-- ${line}`);
  return [...header, trigger.body].join("\n");
};

// A view's definition, or the command creating a MongoDB view, which has none.
export const viewSource = (view: ViewMetadata): string => {
  if (!view.mongodb) {
    return view.definition;
  }
  const { viewOn, pipeline, options } = view.mongodb;
  const args = [
    JSON.stringify(view.name),
    JSON.stringify(viewOn),
    pipeline || "[]",
    options,
  ].filter(Boolean);
  return `db.createView(${args.join(", ")})`;
};
