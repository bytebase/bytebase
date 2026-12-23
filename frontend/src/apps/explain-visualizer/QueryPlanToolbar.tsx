import type { ReactNode } from "react";
import { TabsList } from "@/components/ui/tabs";

export function QueryPlanToolbar({
  children,
  note,
  actions,
}: {
  children: ReactNode;
  note?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <div
      data-testid="query-plan-toolbar"
      className="flex min-w-0 w-full shrink-0 flex-wrap items-end gap-x-4 gap-y-2 border-b border-control-border px-4 pt-3"
    >
      <div
        data-testid="query-plan-view-controls"
        className="flex min-w-0 max-w-full flex-wrap items-baseline gap-x-4 gap-y-2"
      >
        <TabsList className="min-w-0 max-w-full flex-wrap border-b-0">
          {children}
        </TabsList>
        {note ? (
          <span className="max-w-full text-sm text-control-light">{note}</span>
        ) : null}
      </div>
      {actions ? (
        <div
          data-testid="query-plan-actions"
          className="ml-auto flex max-w-full shrink-0 flex-wrap items-center gap-2 pb-2"
        >
          {actions}
        </div>
      ) : null}
    </div>
  );
}
