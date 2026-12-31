import { useTranslation } from "react-i18next";
import { LandingAgentComposer } from "@/modules/agent/components/LandingAgentComposer";
import { useAppStore } from "@/stores/app";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { isValidProjectName } from "@/types/v1/project";
import { isSaaSOrDev } from "@/utils/featureGates";
import { useSQLEditorEditorState } from "../store/editor";
import { useToolbarEntry } from "./AgentEntryPoints";

export function WelcomeAgentComposer({
  project,
  workspaceTitle,
  workspaceLanding = false,
}: {
  project?: Project;
  workspaceTitle?: string;
  workspaceLanding?: boolean;
}) {
  const retainedProjectName = useSQLEditorEditorState((state) => state.project);
  const projectName = workspaceLanding ? "" : retainedProjectName;
  const projectContextReady = useSQLEditorEditorState(
    (state) => state.projectContextReady
  );
  const aiEnabled = useAppStore(
    (state) => state.serverInfo?.aiEnabled === true
  );
  const isSaaSMode = useAppStore((state) => state.isSaaSMode());
  const workspaceName = useAppStore((state) => state.workspaceResourceName());
  const user = useAppStore((state) => state.currentUser);
  if (
    (!workspaceLanding && !projectContextReady) ||
    (projectName
      ? !isValidProjectName(projectName) || project?.name !== projectName
      : project !== undefined) ||
    !aiEnabled ||
    !isSaaSOrDev(isSaaSMode) ||
    !workspaceName ||
    !user?.email ||
    user.workspace !== workspaceName
  )
    return null;

  return (
    <AvailableComposer
      key={JSON.stringify([
        workspaceName,
        user.name,
        user.email,
        user.workspace,
        projectName,
      ])}
      project={project}
      workspaceName={workspaceName}
      workspaceTitle={workspaceTitle}
    />
  );
}

function AvailableComposer({
  project,
  workspaceName,
  workspaceTitle,
}: {
  project?: Project;
  workspaceName: string;
  workspaceTitle?: string;
}) {
  const { t } = useTranslation();
  useToolbarEntry(false);
  return (
    <>
      {!project && (
        <h2 className="text-center text-2xl font-semibold text-main">
          {t("sql-editor.landing.task-heading")}
        </h2>
      )}
      <LandingAgentComposer
        sqlEditor
        compact
        contextName={project?.name ?? workspaceName}
        contextTitle={
          project?.title ?? workspaceTitle ?? t("sql-editor.landing.workspace")
        }
        workspaceName={workspaceName}
        placeholder={t("agent.contextual-start.sql-heading")}
      />
    </>
  );
}
