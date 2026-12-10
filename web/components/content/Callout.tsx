import type { ReactNode } from "react";
import { InfoIcon } from "lucide-react";

export function Callout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <aside role="note" className="mt-4 flex gap-3 rounded-lg border bg-muted/50 p-4 text-sm">
      <InfoIcon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="space-y-1">
        <p className="font-semibold">{title}</p>
        <div className="text-muted-foreground">{children}</div>
      </div>
    </aside>
  );
}
