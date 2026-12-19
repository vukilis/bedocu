import { SearchIcon, XIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAdminGroups, useAdminRoles } from "@/lib/api/admin";
import { ANY, EMPTY_FILTER, isFiltered, type UserFilterState } from "./user-filters";

interface Option {
  value: string;
  label: string;
}

function FilterSelect({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: readonly Option[];
  onChange: (v: string) => void;
}) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger size="sm" aria-label={label} className="w-auto min-w-32">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

const STATUS: readonly Option[] = [
  { value: ANY, label: "Any status" },
  { value: "active", label: "Active" },
  { value: "disabled", label: "Disabled" },
];

const TOTP: readonly Option[] = [
  { value: ANY, label: "Any 2FA" },
  { value: "on", label: "2FA on" },
  { value: "off", label: "2FA off" },
];

const LAST_LOGIN: readonly Option[] = [
  { value: ANY, label: "Any last sign-in" },
  { value: "never", label: "Never signed in" },
  { value: "30", label: "Not in 30 days" },
  { value: "90", label: "Not in 90 days" },
];

const pick = <T extends string>(v: string, allowed: readonly Option[]): T =>
  (allowed.some((o) => o.value === v) ? v : ANY) as T;

/** Admin → Users search and filters (filtered on the server, v6.0.0). */
export function UserFilterBar({
  value,
  onChange,
}: {
  value: UserFilterState;
  onChange: (v: UserFilterState) => void;
}) {
  const roles = useAdminRoles().data ?? [];
  const groups = useAdminGroups().data ?? [];
  const set = (patch: Partial<UserFilterState>) => onChange({ ...value, ...patch });

  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="relative min-w-48 flex-1">
        <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          type="search"
          value={value.q}
          placeholder="Search username, name or email"
          aria-label="Search users"
          className="h-8 pl-8"
          maxLength={254}
          onChange={(e) => set({ q: e.target.value })}
        />
      </div>
      <FilterSelect
        label="Status"
        value={value.status}
        options={STATUS}
        onChange={(v) => set({ status: pick(v, STATUS) })}
      />
      <FilterSelect
        label="Role"
        value={value.role}
        options={[
          { value: ANY, label: "Any role" },
          ...roles.map((r) => ({ value: String(r.id), label: r.name })),
        ]}
        onChange={(v) => set({ role: v })}
      />
      {groups.length > 0 && (
        <FilterSelect
          label="Group"
          value={value.group}
          options={[
            { value: ANY, label: "Any group" },
            ...groups.map((g) => ({ value: String(g.id), label: g.name })),
          ]}
          onChange={(v) => set({ group: v })}
        />
      )}
      <FilterSelect
        label="Two-factor"
        value={value.totp}
        options={TOTP}
        onChange={(v) => set({ totp: pick(v, TOTP) })}
      />
      <FilterSelect
        label="Last sign-in"
        value={value.lastLogin}
        options={LAST_LOGIN}
        onChange={(v) => set({ lastLogin: pick(v, LAST_LOGIN) })}
      />
      {isFiltered(value) && (
        <Button variant="ghost" size="sm" onClick={() => onChange(EMPTY_FILTER)}>
          <XIcon /> Clear
        </Button>
      )}
    </div>
  );
}
