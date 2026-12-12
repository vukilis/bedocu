// Icons and colors of projects and collections (v2.4.0). The server stores
// a lucide icon name and a palette color name ("" = default); this module
// maps them to components and classes. Icons are imported by subpath, never
// from the lucide-react barrel (see build/chunks.ts).
import type { LucideIcon } from "lucide-react";
import BookIcon from "lucide-react/icons/book";
import BookOpenIcon from "lucide-react/icons/book-open";
import BoxIcon from "lucide-react/icons/box";
import BriefcaseIcon from "lucide-react/icons/briefcase";
import BugIcon from "lucide-react/icons/bug";
import Building2Icon from "lucide-react/icons/building-2";
import CalendarIcon from "lucide-react/icons/calendar";
import ChartLineIcon from "lucide-react/icons/chart-line";
import ClipboardListIcon from "lucide-react/icons/clipboard-list";
import CloudIcon from "lucide-react/icons/cloud";
import CodeIcon from "lucide-react/icons/code";
import CompassIcon from "lucide-react/icons/compass";
import CpuIcon from "lucide-react/icons/cpu";
import DatabaseIcon from "lucide-react/icons/database";
import FileTextIcon from "lucide-react/icons/file-text";
import FlagIcon from "lucide-react/icons/flag";
import FlaskConicalIcon from "lucide-react/icons/flask-conical";
import FolderIcon from "lucide-react/icons/folder";
import GitBranchIcon from "lucide-react/icons/git-branch";
import GlobeIcon from "lucide-react/icons/globe";
import GraduationCapIcon from "lucide-react/icons/graduation-cap";
import HeartIcon from "lucide-react/icons/heart";
import HouseIcon from "lucide-react/icons/house";
import ImageIcon from "lucide-react/icons/image";
import InboxIcon from "lucide-react/icons/inbox";
import KeyRoundIcon from "lucide-react/icons/key-round";
import LayersIcon from "lucide-react/icons/layers";
import LayoutGridIcon from "lucide-react/icons/layout-grid";
import LifeBuoyIcon from "lucide-react/icons/life-buoy";
import LightbulbIcon from "lucide-react/icons/lightbulb";
import LockIcon from "lucide-react/icons/lock";
import MapIcon from "lucide-react/icons/map";
import MegaphoneIcon from "lucide-react/icons/megaphone";
import MonitorIcon from "lucide-react/icons/monitor";
import NetworkIcon from "lucide-react/icons/network";
import NotebookPenIcon from "lucide-react/icons/notebook-pen";
import PackageIcon from "lucide-react/icons/package";
import PaletteIcon from "lucide-react/icons/palette";
import PuzzleIcon from "lucide-react/icons/puzzle";
import RocketIcon from "lucide-react/icons/rocket";
import ServerIcon from "lucide-react/icons/server";
import SettingsIcon from "lucide-react/icons/settings";
import ShieldIcon from "lucide-react/icons/shield";
import SmartphoneIcon from "lucide-react/icons/smartphone";
import StarIcon from "lucide-react/icons/star";
import TargetIcon from "lucide-react/icons/target";
import TerminalIcon from "lucide-react/icons/terminal";
import UserIcon from "lucide-react/icons/user";
import UsersIcon from "lucide-react/icons/users";
import WalletIcon from "lucide-react/icons/wallet";
import WrenchIcon from "lucide-react/icons/wrench";
import ZapIcon from "lucide-react/icons/zap";

/** The icons a project or collection can pick, in picker order (name → component). */
export const LOCATION_ICONS: ReadonlyMap<string, LucideIcon> = new Map<string, LucideIcon>([
  ["folder", FolderIcon],
  ["book", BookIcon],
  ["book-open", BookOpenIcon],
  ["notebook-pen", NotebookPenIcon],
  ["file-text", FileTextIcon],
  ["code", CodeIcon],
  ["terminal", TerminalIcon],
  ["server", ServerIcon],
  ["database", DatabaseIcon],
  ["cloud", CloudIcon],
  ["rocket", RocketIcon],
  ["shield", ShieldIcon],
  ["lock", LockIcon],
  ["key-round", KeyRoundIcon],
  ["users", UsersIcon],
  ["user", UserIcon],
  ["briefcase", BriefcaseIcon],
  ["layers", LayersIcon],
  ["layout-grid", LayoutGridIcon],
  ["box", BoxIcon],
  ["package", PackageIcon],
  ["puzzle", PuzzleIcon],
  ["wrench", WrenchIcon],
  ["settings", SettingsIcon],
  ["cpu", CpuIcon],
  ["globe", GlobeIcon],
  ["network", NetworkIcon],
  ["git-branch", GitBranchIcon],
  ["bug", BugIcon],
  ["flask-conical", FlaskConicalIcon],
  ["lightbulb", LightbulbIcon],
  ["target", TargetIcon],
  ["flag", FlagIcon],
  ["star", StarIcon],
  ["heart", HeartIcon],
  ["calendar", CalendarIcon],
  ["chart-line", ChartLineIcon],
  ["megaphone", MegaphoneIcon],
  ["graduation-cap", GraduationCapIcon],
  ["palette", PaletteIcon],
  ["image", ImageIcon],
  ["map", MapIcon],
  ["compass", CompassIcon],
  ["house", HouseIcon],
  ["building-2", Building2Icon],
  ["wallet", WalletIcon],
  ["life-buoy", LifeBuoyIcon],
  ["zap", ZapIcon],
  ["inbox", InboxIcon],
  ["clipboard-list", ClipboardListIcon],
  ["monitor", MonitorIcon],
  ["smartphone", SmartphoneIcon],
]);

/** The icon for a stored name; unknown or empty names fall back to the default. */
export function locationIcon(name: string | null | undefined, fallback: LucideIcon): LucideIcon {
  return (name && LOCATION_ICONS.get(name)) || fallback;
}

/** Named palette colors the server accepts ("" = default). */
export const LOCATION_COLORS = [
  "gray",
  "red",
  "orange",
  "amber",
  "green",
  "teal",
  "blue",
  "indigo",
  "violet",
  "pink",
] as const;

export type LocationColor = (typeof LOCATION_COLORS)[number];

// Full class strings, so Tailwind sees them. 600 in light, 400 in dark: both
// readable on the sidebar background.
const TEXT: Record<LocationColor, string> = {
  gray: "text-gray-500 dark:text-gray-400",
  red: "text-red-600 dark:text-red-400",
  orange: "text-orange-600 dark:text-orange-400",
  amber: "text-amber-600 dark:text-amber-400",
  green: "text-green-600 dark:text-green-400",
  teal: "text-teal-600 dark:text-teal-400",
  blue: "text-blue-600 dark:text-blue-400",
  indigo: "text-indigo-600 dark:text-indigo-400",
  violet: "text-violet-600 dark:text-violet-400",
  pink: "text-pink-600 dark:text-pink-400",
};

const SWATCH: Record<LocationColor, string> = {
  gray: "bg-gray-500 dark:bg-gray-400",
  red: "bg-red-600 dark:bg-red-400",
  orange: "bg-orange-600 dark:bg-orange-400",
  amber: "bg-amber-600 dark:bg-amber-400",
  green: "bg-green-600 dark:bg-green-400",
  teal: "bg-teal-600 dark:bg-teal-400",
  blue: "bg-blue-600 dark:bg-blue-400",
  indigo: "bg-indigo-600 dark:bg-indigo-400",
  violet: "bg-violet-600 dark:bg-violet-400",
  pink: "bg-pink-600 dark:bg-pink-400",
};

export function isLocationColor(color: string | null | undefined): color is LocationColor {
  return !!color && Object.hasOwn(TEXT, color);
}

/** Text color class of an icon in this color; "" (or unknown) = the row's own color. */
export function locationColorClass(color: string | null | undefined): string {
  return isLocationColor(color) ? TEXT[color] : "";
}

/** Background class of a color swatch. */
export function locationSwatchClass(color: LocationColor): string {
  return SWATCH[color];
}
