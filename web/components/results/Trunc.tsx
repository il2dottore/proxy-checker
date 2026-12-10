"use client";

import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

// Trunc shortens a long value with an ellipsis. It is focusable so keyboard and
// touch users can open the tooltip carrying the full text.
export function Trunc({ value, className }: { value: string; className?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          tabIndex={0}
          className={cn(
            "inline-block max-w-[16ch] truncate align-bottom focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none",
            className,
          )}
        >
          {value}
        </span>
      </TooltipTrigger>
      <TooltipContent className="break-all">{value}</TooltipContent>
    </Tooltip>
  );
}
