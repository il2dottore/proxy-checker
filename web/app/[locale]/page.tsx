import { getTranslations } from "next-intl/server";
import { CheckerCard } from "@/components/checker/CheckerCard";
import { Article } from "@/components/content/Article";
import { Faq } from "@/components/content/Faq";
import { Toc } from "@/components/content/Toc";
import { homeFaq, homeSections } from "@/content/home";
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
      <div className="mt-12 grid gap-10 lg:grid-cols-[14rem_minmax(0,1fr)]">
        <Toc items={[...homeSections.map(({ id, title }) => ({ id, title })), { id: "faq", title: "FAQ" }]} />
        <div className="max-w-3xl space-y-10">
          <Article sections={homeSections} />
          <section aria-labelledby="faq" className="scroll-mt-20">
            <h2 id="faq" className="text-xl font-semibold">
              Frequently asked questions
            </h2>
            <Faq items={homeFaq} />
          </section>
        </div>
      </div>
    </section>
  );
}
