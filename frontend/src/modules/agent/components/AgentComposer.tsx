import type { ReactNode } from "react";

interface AgentComposerProps {
  children: ReactNode;
  header?: ReactNode;
  footer: ReactNode;
  action: ReactNode;
}

export function AgentComposer({
  children,
  header,
  footer,
  action,
}: AgentComposerProps) {
  return (
    <div
      className="@container/agent-composer min-w-0 rounded-sm border border-accent/60 bg-background focus-within:border-accent focus-within:ring-1 focus-within:ring-accent"
      data-agent-composer
    >
      {header ? <div className="px-3 pt-2">{header}</div> : null}
      <div className="relative" data-agent-composer-body>
        {children}
      </div>
      <div
        className="flex flex-nowrap items-center justify-end gap-2 px-3 pb-3"
        data-agent-composer-footer
      >
        <div className="flex min-w-0 flex-1 items-center gap-2 text-xs text-control-light empty:hidden">
          {footer}
        </div>
        <div className="flex min-w-0 max-w-full shrink-0 items-end">
          {action}
        </div>
      </div>
    </div>
  );
}
