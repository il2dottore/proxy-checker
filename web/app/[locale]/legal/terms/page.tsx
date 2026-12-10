import { getTranslations } from "next-intl/server";
import { pageMetadata } from "@/lib/seo";

export async function generateMetadata() {
  const t = await getTranslations("Meta");
  return pageMetadata({ title: t("termsTitle"), description: t("termsDescription"), path: "/legal/terms" });
}

export default function TermsPage() {
  return (
    <article className="max-w-3xl space-y-6">
      <h1 className="text-3xl font-bold tracking-tight">Terms of use</h1>
      <p className="text-muted-foreground">By using ProxyProbe you agree to the rules below.</p>

      <section>
        <h2 className="text-xl font-semibold">Acceptable use</h2>
        <ul className="mt-2 list-disc space-y-1 pl-6 text-muted-foreground">
          <li>
            Only check proxies you own, run, or have permission to test. Do not point the checker at infrastructure you
            do not control, and do not use it to scan networks or look for open proxies to abuse.
          </li>
          <li>Do not try to overload the service, bypass its limits or interfere with other people&apos;s checks.</li>
          <li>Follow the laws that apply to you, including those on unauthorised access to computer systems.</li>
        </ul>
      </section>

      <section>
        <h2 className="text-xl font-semibold">The service</h2>
        <p className="mt-2 text-muted-foreground">
          Results describe what our servers observed at the moment of the check. They can change, and a rating is a
          guide, not a guarantee that a proxy will work for your purpose. The service is provided as is, without
          warranty, and may change or pause at any time.
        </p>
      </section>

      <section>
        <h2 className="text-xl font-semibold">Abuse reports</h2>
        <p className="mt-2 text-muted-foreground">
          If you believe ProxyProbe traffic was aimed at your systems, write to the contact address in the footer with
          the time and the address involved. We review reports promptly and block the source of confirmed abuse.
        </p>
      </section>

      <section>
        <h2 className="text-xl font-semibold">Changes</h2>
        <p className="mt-2 text-muted-foreground">
          We may update these terms. Continued use after a change means you accept the new version.
        </p>
      </section>
    </article>
  );
}
