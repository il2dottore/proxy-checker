import { cn } from "@/lib/utils";
import type { Tone } from "./format";

const toneStyles: Record<Tone, string> = {
  green: "bg-[var(--status-green-bg)] text-[var(--status-green)] border-[var(--status-green)]/30",
  amber: "bg-[var(--status-amber-bg)] text-[var(--status-amber)] border-[var(--status-amber)]/30",
  red: "bg-[var(--status-red-bg)] text-[var(--status-red)] border-[var(--status-red)]/30",
  none: "bg-[var(--status-none-bg)] text-[var(--status-none)] border-[var(--status-none)]/30",
};

// CountBadge is a small pill whose text carries the value; the tone only reinforces it.
export function CountBadge({
  tone,
  className,
  children,
}: {
  tone: Tone;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <span
      data-tone={tone}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-semibold tabular-nums",
        toneStyles[tone],
        className,
      )}
    >
      <span aria-hidden className="size-1.5 rounded-full bg-current" />
      {children}
    </span>
  );
}
