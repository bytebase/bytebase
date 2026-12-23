import { ChevronDown } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import { Tooltip } from "@/components/ui/tooltip";
import type { LandingStarterId } from "../logic/landingStarters";

interface LandingStarterSelectorProps<T extends string> {
  starterIds: T[];
  getLabel?: (starterId: T) => string;
  disabled?: boolean;
  onSelect: (starterId: T) => void;
}

export function LandingStarterSelector<T extends string = LandingStarterId>({
  starterIds,
  getLabel,
  disabled = false,
  onSelect,
}: LandingStarterSelectorProps<T>) {
  const { t } = useTranslation();
  const [primary, ...alternatives] = starterIds;

  if (!primary) {
    return null;
  }

  const labelFor = (starterId: T) =>
    getLabel?.(starterId) ?? t(`agent.landing-starters.${starterId}`);

  return (
    <div className="flex min-w-0 items-center gap-2">
      <Button
        type="button"
        appearance="secondary"
        size="sm"
        className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 text-left whitespace-normal wrap-anywhere"
        disabled={disabled}
        data-testid="landing-starter-primary"
        onClick={() => onSelect(primary)}
      >
        {labelFor(primary)}
      </Button>
      {alternatives.length > 0 && (
        <DropdownMenu>
          <Tooltip content={t("agent.landing-starters.more")}>
            <DropdownMenuTrigger
              render={
                <IconButton
                  icon={ChevronDown}
                  type="button"
                  appearance="secondary"
                  size="sm"
                  className="shrink-0"
                  disabled={disabled}
                  aria-label={t("agent.landing-starters.more")}
                  data-testid="landing-starter-overflow"
                />
              }
            />
          </Tooltip>
          <DropdownMenuContent
            align="start"
            aria-label={t("agent.landing-starters.menu")}
            data-testid="landing-starter-menu"
            className="w-80 max-w-[calc(100vw-2rem)] max-h-64 overflow-y-auto p-1"
          >
            {alternatives.map((starterId) => (
              <DropdownMenuItem
                key={starterId}
                disabled={disabled}
                data-starter-id={starterId}
                className="h-auto min-w-0 whitespace-normal break-words py-1.5"
                onClick={() => onSelect(starterId)}
              >
                {labelFor(starterId)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}
