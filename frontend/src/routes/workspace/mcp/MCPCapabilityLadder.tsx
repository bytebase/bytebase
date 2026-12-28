import { ExternalLink } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  MCPCapabilityList,
  type MCPCapabilityListProps,
} from "@/components/mcp/MCPCapabilityList";
import { MCP_CAPABILITY_ROWS } from "@/components/mcp/mcpCapabilityRows";
import { cn } from "@/lib/utils";
import { MCPFold } from "./MCPFold";

/** The docs table that lists what each capability row covers. */
export const MCP_CAPABILITY_DOCS_URL =
  "https://docs.bytebase.com/integrations/mcp#what-each-mode-allows";

interface Props extends MCPCapabilityListProps {
  readonly expanded: boolean;
  readonly onExpandedChange: (expanded: boolean) => void;
  /** Takes the list's place where the admin picks the rows. */
  readonly children?: ReactNode;
}

/** What a policy allows: one line, and the capability rows folded behind it. */
export function MCPCapabilityLadder({
  expanded,
  onExpandedChange,
  children,
  ...list
}: Props) {
  const { t } = useTranslation();
  return (
    <MCPFold
      title={t("settings.mcp.ladder.heading")}
      count={t("settings.mcp.ladder.total", {
        allowed: list.allowed.length,
        total: MCP_CAPABILITY_ROWS.length,
      })}
      open={expanded}
      onOpenChange={onExpandedChange}
      className={cn("pb-2", children && "pt-1")}
    >
      {children || <MCPCapabilityList heading="h4" {...list} />}
      <a
        href={MCP_CAPABILITY_DOCS_URL}
        target="_blank"
        rel="noopener noreferrer"
        className="inline-flex w-fit items-center gap-x-1 text-sm text-accent hover:underline"
      >
        {t("settings.mcp.ladder.docs-link")}
        <ExternalLink className="size-3" aria-hidden="true" />
      </a>
    </MCPFold>
  );
}
