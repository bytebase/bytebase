import type { ReactNode } from "react";
import { Alert } from "@/components/ui/alert";

export function NeonWarning({
  title,
  description,
  actions,
  children,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <Alert
      variant="warning"
      className="text-warning-hover"
      title={title}
      description={
        description === undefined ? undefined : (
          <span className="text-control">{description}</span>
        )
      }
      actions={actions}
    >
      {children}
    </Alert>
  );
}
