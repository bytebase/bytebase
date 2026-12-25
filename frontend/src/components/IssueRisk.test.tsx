import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { RiskLevel } from "@/types/proto-es/v1/common_pb";
import { IssueRisk } from "./IssueRisk";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

test.each([
  [RiskLevel.LOW, "low", "shield"],
  [RiskLevel.MODERATE, "moderate", "triangle-alert"],
  [RiskLevel.HIGH, "high", "octagon-alert"],
] as const)("keeps %s recognizable in Review, approval and compact rows", (riskLevel, level, shape) => {
  const { container, rerender } = render(<IssueRisk presentation="review" riskLevel={riskLevel} />);
  expect(screen.getByText("issue.risk-level."+level+"-risk")).toBeVisible();
  expect(container.firstElementChild).toHaveClass(
    "border-control-border",
    "max-w-full",
    "wrap-anywhere",
    "normal-nums"
  );
  expect(container.querySelector(".lucide-"+shape)).toHaveAttribute("aria-hidden","true");
  expect(screen.queryByRole("img")).toBeNull();

  rerender(<IssueRisk presentation="approval" riskLevel={riskLevel} title="DBA review" />);
  expect(screen.getByRole("img")).toHaveAccessibleName("issue.risk-level."+level+"-risk"+". DBA review");
  expect(screen.getByRole("img").querySelector(".lucide-"+shape)).not.toBeNull();
  rerender(<IssueRisk presentation="list" riskLevel={riskLevel} />);
  if(riskLevel === RiskLevel.LOW){
    expect(container).toBeEmptyDOMElement();
  }else{
    expect(screen.getByRole("img")).toHaveAccessibleName("issue.risk-level."+level+"-risk");
    expect(screen.getByRole("img").querySelector(".lucide-"+shape)).not.toBeNull();
  }
});

test.each([RiskLevel.RISK_LEVEL_UNSPECIFIED, 999 as RiskLevel])("does not invent a level for %s",riskLevel=>{
  const {container}=render(<IssueRisk presentation="review" riskLevel={riskLevel} />);
  expect(container).toBeEmptyDOMElement();
});
