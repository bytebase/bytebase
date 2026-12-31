import { HighlightLabelText } from "@/components/HighlightLabelText";
import { EllipsisText } from "@/components/ui/ellipsis-text";

interface EllipsisCellProps {
  readonly content: string;
  readonly keyword?: string;
  readonly tooltip?: string;
  readonly className?: string;
}

export function EllipsisCell({
  content,
  keyword,
  tooltip,
  className,
}: EllipsisCellProps) {
  return (
    <EllipsisText
      className={className}
      text={content}
      tooltipContent={
        <HighlightLabelText text={tooltip ?? content} keyword={keyword} />
      }
    >
      <HighlightLabelText text={content} keyword={keyword} />
    </EllipsisText>
  );
}
