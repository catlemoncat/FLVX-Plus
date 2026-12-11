import { Check, Monitor, Moon, Palette, Sun } from "lucide-react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useThemeContext } from "@/themes/context";

export const LIGHT_THEME_ID = "light-clean";

type Appearance = "light" | "classic" | "dark" | "system";

const OPTIONS: Array<{
  value: Appearance;
  label: string;
  hint: string;
  icon: typeof Sun;
}> = [
  { value: "light", label: "浅色", hint: "白色侧栏，整页浅色", icon: Sun },
  {
    value: "classic",
    label: "经典",
    hint: "深蓝侧栏 + 浅色内容区",
    icon: Palette,
  },
  { value: "dark", label: "深色", hint: "整页深色", icon: Moon },
  {
    value: "system",
    label: "跟随系统",
    hint: "按系统设置切换浅色/深色",
    icon: Monitor,
  },
];

/** 顶栏的外观切换菜单：浅色 / 经典 / 深色 / 跟随系统 */
export function AppearanceMenu({ compact = false }: { compact?: boolean }) {
  const { mode, effectiveMode, activeThemeId, switchTheme, setMode } =
    useThemeContext();
  const isDark = effectiveMode === "dark";

  const current: Appearance =
    mode === "dark"
      ? "dark"
      : mode === "system"
        ? "system"
        : activeThemeId === LIGHT_THEME_ID
          ? "light"
          : "classic";

  const choose = (value: Appearance) => {
    if (value === "dark" || value === "system") {
      setMode(value);

      return;
    }
    setMode("light");
    switchTheme(value === "light" ? LIGHT_THEME_ID : "default");
  };

  const TriggerIcon = isDark ? Moon : Sun;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          aria-label="切换外观"
          className={
            compact
              ? "flex h-9 w-9 items-center justify-center rounded-lg text-default-600 transition-colors hover:bg-default-100 hover:text-foreground"
              : "inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-content1 px-3 text-sm text-default-700 transition-colors hover:bg-default-50 hover:text-foreground dark:bg-transparent dark:hover:bg-default-100"
          }
          title="切换外观"
          type="button"
        >
          <TriggerIcon className={compact ? "h-[18px] w-[18px]" : "h-4 w-4"} />
          {compact ? null : <span className="hidden sm:inline">外观</span>}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuLabel className="text-xs font-medium text-default-500">
          外观
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {OPTIONS.map((opt) => {
          const Icon = opt.icon;
          const active = current === opt.value;

          return (
            <DropdownMenuItem
              key={opt.value}
              className="items-start gap-2.5 py-2"
              onSelect={() => choose(opt.value)}
            >
              <Icon className="mt-0.5 h-4 w-4 shrink-0 text-default-500" />
              <span className="min-w-0 flex-1">
                <span className="block text-sm text-foreground">
                  {opt.label}
                </span>
                <span className="block text-xs text-default-500">
                  {opt.hint}
                </span>
              </span>
              {active ? (
                <Check className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
              ) : null}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
