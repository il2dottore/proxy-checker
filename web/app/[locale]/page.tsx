import { getTranslations } from "next-intl/server";
import { CheckerCard } from "@/components/checker/CheckerCard";
import { pageMetadata } from "@/lib/seo";

export async function generateMetadata() {
  const t = await getTranslations("Meta");
  return pageMetadata({ title: t("homeTitle"), description: t("homeDescription"), path: "/" });
}

export default async function HomePage() {
  const t = await getTranslations("Home");
  return (
    <section>
      <h1 className="text-3xl font-bold tracking-tight">{t("heading")}</h1>
      <p className="mt-3 max-w-2xl text-muted-foreground">{t("lead")}</p>
      <div className="mt-6">
        <CheckerCard />
      </div>
    </section>
  );
}
