import type { TFunction } from "i18next";
import { EyeOff } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Button } from "@/components/ui/button";
import { useAppProject } from "@/hooks/useAppProject";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  type QueryResult_MaskingRefusal,
  QueryResult_MaskingRefusal_Reason,
} from "@/types/proto-es/v1/sql_service_pb";
import { AccessGrantRequestDrawer } from "./AccessGrantRequestDrawer";
import { useRequestDrawerHost } from "./RequestDrawerHost";

interface Props {
  readonly statement: string;
  // The schema and container the statement ran with. A grant applies only to
  // the same ones.
  readonly schema: string;
  readonly container: string;
  readonly refusal: QueryResult_MaskingRefusal;
}

const refusalReason = (t: TFunction, refusal: QueryResult_MaskingRefusal) => {
  const objects = refusal.objects.join(", ");
  if (refusal.reason === QueryResult_MaskingRefusal_Reason.UNTRACED_COLUMNS) {
    return objects
      ? t("sql-editor.masking-refusal.untraced-objects", { objects })
      : t("sql-editor.masking-refusal.untraced-query");
  }
  return objects
    ? t("sql-editor.masking-refusal.masked-columns", { columns: objects })
    : t("sql-editor.masking-refusal.masked-data");
};

/**
 * Shown on a statement that data masking refused for its conditions. Clicking
 * it opens the access-grant drawer with unmask checked, filled in with the
 * statement, the databases it reads and why it was refused.
 */
export function RequestUnmaskButton({
  statement,
  schema,
  container,
  refusal,
}: Props) {
  const { t } = useTranslation();
  const drawerHost = useRequestDrawerHost();
  const [showDrawer, setShowDrawer] = useState(false);
  const project = useAppProject(useSQLEditorEditorState((s) => s.project));

  const request = {
    query: statement,
    targets: refusal.databases,
    schema,
    container,
    unmask: true,
    reason: refusalReason(t, refusal),
  };

  return (
    <div className="flex min-w-0 max-w-full">
      <PermissionGuard
        permissions={["bb.accessGrants.create"]}
        project={project}
      >
        {({ disabled }) => (
          <Button
            size="sm"
            disabled={disabled}
            onClick={() => {
              if (drawerHost) {
                drawerHost.openAccessGrantDrawer(request);
              } else {
                setShowDrawer(true);
              }
            }}
            className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
          >
            <EyeOff className="size-3.5 shrink-0" />
            {t("sql-editor.request-unmask")}
          </Button>
        )}
      </PermissionGuard>

      {showDrawer && (
        <AccessGrantRequestDrawer
          {...request}
          onClose={() => setShowDrawer(false)}
        />
      )}
    </div>
  );
}
