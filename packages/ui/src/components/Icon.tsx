import {
  Maximize4,
  MinusCirlce,
  Global,
  Check,
  TextalignJustifyleft,
  Activity,
  Add,
  ArrowDown2,
  ArrowLeft2,
  ArrowRight2,
  ArrowUp2,
  Book1,
  Box,
  Building,
  Calendar,
  Category,
  Clock,
  CloseCircle,
  Code,
  Command,
  Copy,
  Danger,
  DocumentDownload,
  Driver,
  Edit2,
  ExportSquare,
  Eye,
  EyeSlash,
  Filter,
  Folder2,
  Forbidden2,
  Hierarchy,
  Hierarchy3,
  InfoCircle,
  Key,
  Layer,
  Link2,
  Lock1,
  Logout,
  HamburgerMenu,
  Monitor,
  Moon,
  More,
  Notification,
  Pause,
  People,
  Play,
  Profile2User,
  ProfileCircle,
  Refresh2,
  Repeat,
  SearchNormal1,
  Send2,
  Setting2,
  ShieldTick,
  Ship,
  SidebarLeft,
  Sun1,
  Tag,
  TickCircle,
  Trash,
  Warning2,
  type Icon as IconComponent,
} from "iconsax-reactjs";

const ICONS = {
  overview: Category,
  projects: Folder2,
  pipelines: Hierarchy,
  graph: Hierarchy3,
  registry: Box,
  releases: Tag,
  deployments: Send2,
  runners: Driver,
  cluster: Layer,
  organization: Building,
  instance: ShieldTick,
  docs: Book1,
  api: Code,
  tokens: Key,
  settings: Setting2,
  notifications: Notification,
  search: SearchNormal1,
  command: Command,
  logout: Logout,
  menu: HamburgerMenu,
  sidebar: SidebarLeft,
  moon: Moon,
  sun: Sun1,
  monitor: Monitor,
  user: ProfileCircle,
  members: Profile2User,
  people: People,
  lock: Lock1,
  link: Link2,
  activity: Activity,
  ship: Ship,
  add: Add,
  edit: Edit2,
  trash: Trash,
  copy: Copy,
  refresh: Refresh2,
  rotate: Repeat,
  play: Play,
  pause: Pause,
  download: DocumentDownload,
  external: ExportSquare,
  eye: Eye,
  eyeOff: EyeSlash,
  filter: Filter,
  more: More,
  maximize: Maximize4,
  wrap: TextalignJustifyleft,
  clock: Clock,
  calendar: Calendar,
  chevronDown: ArrowDown2,
  chevronUp: ArrowUp2,
  chevronLeft: ArrowLeft2,
  chevronRight: ArrowRight2,
  success: TickCircle,
  failure: CloseCircle,
  warning: Warning2,
  danger: Danger,
  info: InfoCircle,
  forbidden: Forbidden2,
  minus: MinusCirlce,
  globe: Global,
  check: Check,
} satisfies Record<string, IconComponent>;

export type IconName = keyof typeof ICONS;
export type IconVariant = "Linear" | "Bold" | "Bulk" | "TwoTone";

export type IconProps = {
  name: IconName;
  size?: number;
  variant?: IconVariant;
  label?: string;
  className?: string;
};

export function Icon({ name, size = 16, variant = "Linear", label, className }: IconProps) {
  const Glyph = ICONS[name];
  return (
    <Glyph
      size={size}
      variant={variant}
      color="currentColor"
      className={className}
      focusable="false"
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    />
  );
}
