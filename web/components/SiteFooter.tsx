import { useTranslations } from "next-intl";
import { Link } from "@/i18n/navigation";

export function SiteFooter() {
  const t = useTranslations("Footer");
  const year = new Date().getFullYear();
  return (
    <footer className="mt-16 border-t bg-card">
      <div className="mx-auto flex max-w-6xl flex-col gap-3 px-4 py-6 text-sm text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
        <p>
          © {year} ProxyProbe. {t("rights")}
        </p>
        <nav className="flex flex-wrap gap-x-5 gap-y-1">
          <Link href="/legal/privacy" className="hover:text-foreground hover:underline">
            {t("privacy")}
          </Link>
          <Link href="/legal/terms" className="hover:text-foreground hover:underline">
            {t("terms")}
          </Link>
          <a href={`mailto:${t("contactAddress")}`} className="hover:text-foreground hover:underline">
            {t("contact")}
          </a>
        </nav>
      </div>
    </footer>
  );
}
