import { useTranslation } from "react-i18next";
import { useAvailableActions } from "../SchemaPane/availableActions";
import { ActionBarTabItem } from "./ActionBarTabItem";

/**
 * Vertical column of one button per `viewState` action (Info / Tables /
 * Views / Functions / Procedures / + engine-conditional Sequences /
 * External Tables / Packages / Diagram). Rendered in the AsidePanel's
 * Schema column when a connection is active.
 */
export function ActionBar() {
  const { t } = useTranslation();
  const actions = useAvailableActions();

  return (
    <div className="h-full flex flex-col items-stretch justify-between overflow-hidden text-sm p-1 shrink-0">
      <div
        role="group"
        aria-label={t("common.schema")}
        className="flex flex-col gap-y-1"
      >
        {actions.map((action) => (
          <ActionBarTabItem key={action.view} action={action} />
        ))}
      </div>
    </div>
  );
}
