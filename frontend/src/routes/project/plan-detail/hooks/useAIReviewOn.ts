import { useAppStore } from "@/stores/app";
import { aiReviewEnabled } from "../utils/reviewRun";

// Whether the plan gets the AI review: the workspace has AI and its review
// switch on.
export function useAIReviewOn(): boolean {
  return useAppStore((state) => aiReviewEnabled(state.serverInfo));
}
