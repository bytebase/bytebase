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
      title={title}
      description={description}
      actions={actions}
    >
      {children}
    </Alert>
  );
}
