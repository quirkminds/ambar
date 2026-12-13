// Tactile surface shared by every Ambar control. Adapted from opensourceui (MIT, github.com/bidyut10/opensourceui).
// Subtle bevel: a 1px hairline, a 1-3px drop and a soft inner shade at the bottom. No long blurs.
import { cn } from "./utils.ts";

/** Raised key on a light fill (cloud, sky). */
export const RAISED_LIGHT = "shadow-(shadow:--tactile-raised-light)";

/** Raised key on a dark or saturated fill (leaf, danger). */
export const RAISED_DARK = "shadow-(shadow:--tactile-raised-dark)";

/** Raised neutral key that adapts from light cloud to elevated dark secondary. */
export const RAISED_SURFACE = "shadow-(shadow:--tactile-raised-surface)";

/** Raised primary key that adapts from dark ink to light cloud in dark mode. */
export const RAISED_INK = "shadow-(shadow:--tactile-raised-ink)";

/** Key pushed in, while held. */
export const PRESS_ACTIVE = "active:translate-y-px active:shadow-(shadow:--tactile-press)";

/** Key latched in: pressed toggles and selected segments. */
export const PRESS_LATCHED = "data-pressed:translate-y-px data-pressed:shadow-(shadow:--tactile-press)";

/** Raised key that appears when a segment is selected. */
export const SELECTED_RAISED = "data-pressed:shadow-(shadow:--tactile-raised-surface)";

/** Recessed well that holds keys (segmented control, switch track). */
export const WELL = "bg-well shadow-(shadow:--tactile-well)";

/** Behavior every tactile control shares: focus, motion, disabled. */
export const TACTILE_BASE = cn(
  "inline-flex shrink-0 cursor-pointer items-center justify-center font-medium outline-hidden select-none",
  "transition-[filter,box-shadow,transform,background-color,color] duration-200 ease-tactile motion-reduce:transition-none",
  "focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-2 focus-visible:outline-ring",
  "disabled:pointer-events-none disabled:opacity-40 data-disabled:pointer-events-none data-disabled:opacity-40",
);

export type TactileTone = "ink" | "cloud" | "sky" | "leaf" | "danger";

export const TONE: Record<TactileTone, string> = {
  // Primary key: ink on light surfaces, cloud on dark surfaces; bevel adapts through --tactile-raised-ink.
  ink: cn("bg-ink text-cloud hover:brightness-125 dark:bg-cloud dark:text-ink dark:hover:brightness-95", RAISED_INK),
  cloud: cn("bg-cloud text-ink hover:brightness-[0.98] dark:bg-secondary dark:text-foreground dark:hover:brightness-110", RAISED_SURFACE),
  sky: cn("bg-sky text-ink hover:brightness-[1.04]", RAISED_LIGHT),
  leaf: cn("bg-leaf text-cloud hover:brightness-110", RAISED_DARK),
  danger: cn("bg-destructive text-cloud hover:brightness-110", RAISED_DARK),
};

