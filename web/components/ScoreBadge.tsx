import { cn } from "@/lib/utils";

export type ScoreBand = "green" | "lightgreen" | "amber" | "red" | "none";

// scoreBand maps a 0-5 rating to its colour band; null means "not rated".
export function scoreBand(score: number | null): ScoreBand {
  if (score === null) return "none";
  if (score >= 4.5) return "green";
  if (score >= 3.0) return "lightgreen";
  if (score >= 1.5) return "amber";
  return "red";
}

const bandStyles: Record<ScoreBand, string> = {
  green: "bg-[var(--status-green-bg)] text-[var(--status-green)] border-[var(--status-green)]/30",
  lightgreen: "bg-[var(--status-lightgreen-bg)] text-[var(--status-lightgreen)] border-[var(--status-lightgreen)]/30",
  amber: "bg-[var(--status-amber-bg)] text-[var(--status-amber)] border-[var(--status-amber)]/30",
  red: "bg-[var(--status-red-bg)] text-[var(--status-red)] border-[var(--status-red)]/30",
  none: "bg-[var(--status-none-bg)] text-[var(--status-none)] border-[var(--status-none)]/30",
};

const bandLabels: Record<ScoreBand, string> = {
  green: "Excellent",
  lightgreen: "Good",
  amber: "Fair",
  red: "Poor",
  none: "Not rated",
};

// ScoreBadge shows the score with a band word so colour is never the only cue.
export function ScoreBadge({ score, className }: { score: number | null; className?: string }) {
  const band = scoreBand(score);
  return (
    <span
      data-band={band}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-semibold tabular-nums",
        bandStyles[band],
        className,
      )}
    >
      <span aria-hidden className="size-1.5 rounded-full bg-current" />
      {score === null ? "–" : score.toFixed(1)}
      <span className="font-medium">{bandLabels[band]}</span>
    </span>
  );
}
