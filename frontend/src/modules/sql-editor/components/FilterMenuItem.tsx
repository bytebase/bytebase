import { Switch } from "@/components/ui/switch";

type Props = {
  readonly label: string;
  readonly value: boolean;
  readonly onValueChange: (value: boolean) => void;
};

export function FilterMenuItem({ label, value, onValueChange }: Props) {
  return (
    <div className="flex px-3 py-2 text-sm">
      <Switch
        label={label}
        size="sm"
        checked={value}
        onCheckedChange={onValueChange}
      />
    </div>
  );
}
