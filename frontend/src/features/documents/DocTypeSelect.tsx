import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { DocType } from "@/lib/api/types";
import { DOC_TYPES } from "./doc-types";

/** Picks a note's type (editor header, /new). */
export function DocTypeSelect({
  value,
  onChange,
  labelledBy,
  disabled,
  className,
}: {
  value: DocType;
  onChange: (type: DocType) => void;
  labelledBy?: string;
  disabled?: boolean;
  className?: string;
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as DocType)} disabled={disabled}>
      <SelectTrigger
        className={className}
        aria-label={labelledBy ? undefined : "Note type"}
        aria-labelledby={labelledBy}
        title="Note type"
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper" align="start">
        {DOC_TYPES.map(({ type, label, Icon }) => (
          <SelectItem key={type} value={type}>
            <Icon aria-hidden="true" />
            {label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
