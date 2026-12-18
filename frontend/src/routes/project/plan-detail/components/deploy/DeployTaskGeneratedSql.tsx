import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { ReadonlyMonaco } from "@/components/monaco";
import { generatedSqlOf } from "@/components/task-run-log/model";
import { useFinishedTaskRunLogEntries } from "@/components/task-run-log/useTaskRunLogData";
import type { TaskRun } from "@/types/proto-es/v1/rollout_service_pb";

// A done declarative run's generated SQL, read from its log: the editor a
// normal task shows its statement in, or a line saying nothing ran.
export function DeployTaskGeneratedSql({ taskRun }: { taskRun: TaskRun }) {
  const { t } = useTranslation();
  const { entries, status } = useFinishedTaskRunLogEntries(
    taskRun.name,
    taskRun.status
  );
  const sql = useMemo(() => generatedSqlOf(entries), [entries]);

  // The log below reports its own load error.
  if (status === "error" || status === "idle") return null;
  if (status === "success" && !sql) {
    return (
      <div className="rounded-sm border p-3 text-sm text-control-light">
        {t("rollout.task.up-to-date")}
      </div>
    );
  }
  return (
    <div>
      <div className="mb-1 text-sm font-medium text-control">
        {t("common.statement")}
      </div>
      {status === "success" ? (
        <ReadonlyMonaco
          className="relative rounded-sm border text-sm"
          content={sql}
          language="sql"
          min={128}
          max={256}
        />
      ) : (
        // min-h-32 matches the editor's min height, as the statement's does.
        <div className="flex min-h-32 items-center justify-center rounded-sm border p-3 text-sm text-control-light">
          {t("common.loading")}
        </div>
      )}
    </div>
  );
}
