import { useMemo } from "react";
import { DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import { useServerInfo } from "@/hooks/useAppState";

export function VersionMenuItem() {
  const serverInfo = useServerInfo();

  const version = serverInfo?.version ?? "";
  const gitCommitBE = serverInfo?.gitCommit || "unknown";
  const gitCommitFE = import.meta.env.GIT_COMMIT || "unknown";

  const formattedVersion = useMemo(() => {
    if (version && version.split(".").length === 3) {
      return `v${version}`;
    }
    return version || "unknown";
  }, [version]);

  if (serverInfo?.saas) {
    return null;
  }

  return (
    <>
      <DropdownMenuSeparator />
      <div className="flex flex-col gap-1 px-2 py-1.5 text-xs text-control-light">
        <div>{formattedVersion}</div>
        <div className="font-mono">
          BE {gitCommitBE.slice(0, 7)} · FE {gitCommitFE.slice(0, 7)}
        </div>
      </div>
    </>
  );
}
