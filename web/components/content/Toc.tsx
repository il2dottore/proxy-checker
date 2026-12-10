"use client";

import { useCallback, useEffect, useState } from "react";
import { useIntersectionObserver } from "usehooks-ts";
import { cn } from "@/lib/utils";

export type TocItem = { id: string; title: string };

type ItemProps = {
  item: TocItem;
  current: boolean;
  onVisibleChange: (id: string, visible: boolean) => void;
};

// TocLink watches the section it points to and reports when it enters or leaves the viewport.
function TocLink({ item, current, onVisibleChange }: ItemProps) {
  const { id, title } = item;
  const onChange = useCallback((visible: boolean) => onVisibleChange(id, visible), [id, onVisibleChange]);
  // A band near the top of the viewport counts as "reading this section".
  const { ref } = useIntersectionObserver({ rootMargin: "0px 0px -60% 0px", onChange });

  useEffect(() => {
    ref(document.getElementById(id));
    return () => ref(null);
  }, [id, ref]);

  return (
    <a
      href={`#${id}`}
      aria-current={current ? "true" : undefined}
      className={cn(
        "block rounded-md px-2 py-1 text-sm text-muted-foreground transition-colors hover:text-foreground",
        "focus-visible:ring-2 focus-visible:ring-ring",
        current && "bg-muted font-medium text-foreground",
      )}
    >
      {title}
    </a>
  );
}

export function Toc({ items, label = "On this page" }: { items: TocItem[]; label?: string }) {
  const [visible, setVisible] = useState<Set<string>>(new Set());

  const onVisibleChange = useCallback((id: string, isVisible: boolean) => {
    setVisible((prev) => {
      if (prev.has(id) === isVisible) return prev;
      const next = new Set(prev);
      if (isVisible) next.add(id);
      else next.delete(id);
      return next;
    });
  }, []);

  // The topmost visible section wins.
  const currentId = items.find((i) => visible.has(i.id))?.id;

  return (
    <nav aria-label={label} className="sticky top-20 hidden self-start lg:block">
      <p className="mb-2 px-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">{label}</p>
      <ul className="space-y-0.5">
        {items.map((item) => (
          <li key={item.id}>
            <TocLink item={item} current={item.id === currentId} onVisibleChange={onVisibleChange} />
          </li>
        ))}
      </ul>
    </nav>
  );
}
