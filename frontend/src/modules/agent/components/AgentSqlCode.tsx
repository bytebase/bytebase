import DOMPurify from "dompurify";
import { useMemo } from "react";
import { hljs } from "@/lib/highlight";

interface AgentSqlCodeProps {
  sql: string;
  className?: string;
}

export function AgentSqlCode({ sql, className }: AgentSqlCodeProps) {
  const html = useMemo(
    () =>
      DOMPurify.sanitize(
        hljs.highlight(sql, { language: "sql", ignoreIllegals: true }).value,
        { ALLOWED_TAGS: ["span"], ALLOWED_ATTR: ["class"] }
      ),
    [sql]
  );

  return (
    <code className={className} dangerouslySetInnerHTML={{ __html: html }} />
  );
}
