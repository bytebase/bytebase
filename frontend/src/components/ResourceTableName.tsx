import type { MouseEventHandler, ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { EllipsisText } from "@/components/ui/ellipsis-text";

export function ResourceTableName({
  text,
  children,
  onOpen,
}: {
  text: string;
  children?: ReactNode;
  onOpen?: MouseEventHandler<HTMLButtonElement>;
}) {
  const label = (
    <EllipsisText text={text} className="min-w-0 text-sm font-medium">
      {children}
    </EllipsisText>
  );
  if (!onOpen) return label;
  return (
    <Button
      type="button"
      appearance="secondary"
      className="h-auto min-w-0 max-w-full justify-start p-0 text-left text-sm hover:underline"
      onClick={(event) => {
        event.stopPropagation();
        onOpen(event);
      }}
    >
      {label}
    </Button>
  );
}
