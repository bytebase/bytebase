import type { ComponentProps, ReactNode } from "react";
import { RadioGroupItem } from "@/components/ui/radio-group";

// A radio option that shows its consequence beside its name, for a choice the
// rest of the form depends on.
export function ChoiceCard({
  title,
  description,
  ...props
}: Omit<ComponentProps<typeof RadioGroupItem>, "children" | "title"> & {
  title: ReactNode;
  description: ReactNode;
}) {
  return (
    <RadioGroupItem {...props} card description={description}>
      {title}
    </RadioGroupItem>
  );
}
