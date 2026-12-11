import * as React from "react";

import { cn } from "@/lib/utils";

type ChipColor =
  | "default"
  | "primary"
  | "secondary"
  | "success"
  | "warning"
  | "danger";
type ChipVariant = "solid" | "flat" | "light" | "bordered" | "dot";
type ChipSize = "sm" | "md" | "lg";

export interface ChipProps extends React.ComponentProps<"span"> {
  color?: ChipColor;
  size?: ChipSize;
  variant?: ChipVariant;
}

const solidClass: Record<ChipColor, string> = {
  default: "bg-default-200 text-default-800 dark:bg-default-200",
  primary: "bg-primary text-white",
  secondary: "bg-secondary text-white",
  success: "bg-success text-white",
  warning: "bg-warning text-white",
  danger: "bg-danger text-white",
};

const flatClass: Record<ChipColor, string> = {
  default:
    "bg-default-100 text-default-700 ring-1 ring-inset ring-default-200/70 dark:bg-default-100 dark:ring-default-200",
  primary:
    "bg-primary-50 text-primary-700 ring-1 ring-inset ring-primary-200/60 dark:bg-primary-500/15 dark:text-primary-300 dark:ring-primary-400/20",
  secondary:
    "bg-secondary-50 text-secondary-700 ring-1 ring-inset ring-secondary-200/60 dark:bg-secondary-500/15 dark:text-secondary-300 dark:ring-secondary-400/20",
  success:
    "bg-success-50 text-success-700 ring-1 ring-inset ring-success-200/60 dark:bg-success-500/15 dark:text-success-300 dark:ring-success-400/20",
  warning:
    "bg-warning-50 text-warning-700 ring-1 ring-inset ring-warning-200/70 dark:bg-warning-500/15 dark:text-warning-300 dark:ring-warning-400/20",
  danger:
    "bg-danger-50 text-danger-700 ring-1 ring-inset ring-danger-200/60 dark:bg-danger-500/15 dark:text-danger-300 dark:ring-danger-400/20",
};

const textClass: Record<ChipColor, string> = {
  default: "text-default-600",
  primary: "text-primary-600 dark:text-primary-300",
  secondary: "text-secondary-600 dark:text-secondary-300",
  success: "text-success-600 dark:text-success-400",
  warning: "text-warning-600 dark:text-warning-400",
  danger: "text-danger-600 dark:text-danger-400",
};

const borderClass: Record<ChipColor, string> = {
  default: "border border-default-300 dark:border-default-300",
  primary: "border border-primary-300 dark:border-primary-400/50",
  secondary: "border border-secondary-300 dark:border-secondary-400/50",
  success: "border border-success-300 dark:border-success-400/50",
  warning: "border border-warning-300 dark:border-warning-400/50",
  danger: "border border-danger-300 dark:border-danger-400/50",
};

const dotClass: Record<ChipColor, string> = {
  default: "bg-default-400",
  primary: "bg-primary",
  secondary: "bg-secondary",
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-danger",
};

function variantClass(color: ChipColor, variant: ChipVariant) {
  switch (variant) {
    case "flat":
      return flatClass[color];
    case "light":
      return textClass[color];
    case "bordered":
      return cn("bg-transparent", borderClass[color], textClass[color]);
    case "dot":
      return cn(
        "bg-content1 border border-border text-default-700 dark:bg-transparent",
      );
    default:
      return solidClass[color];
  }
}

function sizeClass(size: ChipSize) {
  if (size === "sm") {
    return "h-5 px-2 text-[11px] gap-1";
  }
  if (size === "lg") {
    return "h-7 px-3 text-sm gap-1.5";
  }

  return "h-6 px-2.5 text-xs gap-1";
}

export function Chip({
  children,
  className,
  color = "default",
  size = "md",
  variant = "solid",
  ...props
}: ChipProps) {
  return (
    <span
      className={cn(
        "inline-flex max-w-full shrink-0 items-center whitespace-nowrap rounded-full font-medium leading-none transition-colors",
        sizeClass(size),
        variantClass(color, variant),
        className,
      )}
      data-slot="badge"
      {...props}
    >
      {variant === "dot" ? (
        <span
          aria-hidden
          className={cn("h-1.5 w-1.5 rounded-full", dotClass[color])}
        />
      ) : null}
      {children}
    </span>
  );
}
