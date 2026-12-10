import { getTranslations } from "next-intl/server";
import { pageMetadata } from "@/lib/seo";

export async function generateMetadata() {
  const t = await getTranslations("Meta");
  return pageMetadata({ title: t("privacyTitle"), description: t("privacyDescription"), path: "/legal/privacy" });
}

export default function PrivacyPage() {
  return (
    <article className="max-w-3xl space-y-6">
      <h1 className="text-3xl font-bold tracking-tight">Privacy policy</h1>
      <p className="text-muted-foreground">
        ProxyProbe checks proxies you give it. This page says what happens to that list and what we do not collect.
      </p>

      <section>
        <h2 className="text-xl font-semibold">What a check stores</h2>
        <ul className="mt-2 list-disc space-y-1 pl-6 text-muted-foreground">
          <li>
            The proxy addresses and results are kept for 30 minutes after you start a check, so you can follow it and
            reopen the page. After that they are deleted and the link stops working.
          </li>
          <li>
            If a proxy needs a username and password, the credentials are encrypted, kept only for the life of the
            check, never written to logs and never shown on a results page.
          </li>
          <li>Nothing from a check is made public unless you tick the option to publish working proxies.</li>
        </ul>
      </section>

      <section>
        <h2 className="text-xl font-semibold">What we do not do</h2>
        <ul className="mt-2 list-disc space-y-1 pl-6 text-muted-foreground">
          <li>No accounts, advertising or tracking scripts, and no scripts from other companies on our pages.</li>
          <li>No device fingerprinting.</li>
          <li>No selling or sharing of your lists.</li>
        </ul>
      </section>

      <section>
        <h2 className="text-xl font-semibold">Operational data</h2>
        <p className="mt-2 text-muted-foreground">
          Our servers keep short-lived technical logs (time, path, status code, rate-limit counters) to keep the service
          running and to stop abuse. Logs never contain proxy lists or credentials.
        </p>
      </section>

      <section>
        <h2 className="text-xl font-semibold">Questions and requests</h2>
        <p className="mt-2 text-muted-foreground">
          Write to the contact address in the page footer. Because check data expires on its own after 30 minutes, there
          is usually nothing left to delete by the time we reply.
        </p>
      </section>
    </article>
  );
}
