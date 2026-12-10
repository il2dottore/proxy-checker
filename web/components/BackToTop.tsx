"use client";

import { ArrowUpIcon } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";

// BackToTop appears after the reader has scrolled a screen or so.
export function BackToTop() {
  const t = useTranslations("Nav");
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const onScroll = () => setVisible(window.scrollY > 600);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  if (!visible) return null;
  return (
    <Button
      size="icon"
      variant="secondary"
      aria-label={t("backToTop")}
      title={t("backToTop")}
      className="fixed right-4 bottom-4 z-40 rounded-full border shadow-md"
      onClick={() => window.scrollTo({ top: 0, behavior: "smooth" })}
    >
      <ArrowUpIcon />
    </Button>
  );
}
