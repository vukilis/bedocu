import {
  ArchiveIcon,
  BoxesIcon,
  BriefcaseIcon,
  FolderIcon,
  GlobeIcon,
  InfoIcon,
  KeyboardIcon,
  KeyRoundIcon,
  LayersIcon,
  LayoutDashboardIcon,
  LayoutTemplateIcon,
  ListIcon,
  type LucideIcon,
  MonitorSmartphoneIcon,
  PaperclipIcon,
  ScrollTextIcon,
  ShieldBanIcon,
  ShieldCheckIcon,
  ShieldIcon,
  SlidersHorizontalIcon,
  SmileIcon,
  UserCogIcon,
  UserIcon,
  UsersIcon,
} from "lucide-react";
import type { AdminTab, SettingsTab } from "./sections";

/** Icons of the Settings sections (sidebar and in-page tab strip). */
export const SETTINGS_ICONS: Record<SettingsTab, LucideIcon> = {
  profile: UserIcon,
  security: ShieldCheckIcon,
  preferences: SlidersHorizontalIcon,
  shortcuts: KeyboardIcon,
  projects: BriefcaseIcon,
  collections: LayersIcon,
  templates: LayoutTemplateIcon,
  sessions: MonitorSmartphoneIcon,
  logs: ListIcon,
  account: UserCogIcon,
  archive: ArchiveIcon,
  attachments: PaperclipIcon,
  about: InfoIcon,
};

/** Icons of the Admin sections (sidebar and in-page tab strip). */
export const ADMIN_ICONS: Record<AdminTab, LucideIcon> = {
  dashboard: LayoutDashboardIcon,
  users: UsersIcon,
  roles: ShieldIcon,
  groups: BoxesIcon,
  projects: FolderIcon,
  shares: GlobeIcon,
  emojis: SmileIcon,
  authentication: KeyRoundIcon,
  blacklist: ShieldBanIcon,
  logs: ScrollTextIcon,
};
