import { getTranslations } from "next-intl/server";
import { ScoreBadge } from "@/components/ScoreBadge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { pageMetadata } from "@/lib/seo";

export async function generateMetadata() {
  const t = await getTranslations("Meta");
  return pageMetadata({ title: t("ratingTitle"), description: t("ratingDescription"), path: "/rating" });
}

const bands: { range: string; score: number; meaning: string }[] = [
  { range: "4.5 to 5.0", score: 4.8, meaning: "Mobile or residential exit, clean reputation, nearly every service reachable." },
  { range: "3.0 to 4.4", score: 3.6, meaning: "Usable for most work; a few listings or a couple of unreachable services." },
  { range: "1.5 to 2.9", score: 2.2, meaning: "Marginal. Expect blocks on several services or a poorly regarded address." },
  { range: "0 to 1.4", score: 0.8, meaning: "Poor. Listed on many blacklists or blocked by most services." },
];

export default function RatingPage() {
  return (
    <article className="max-w-3xl space-y-8">
      <header>
        <h1 className="text-3xl font-bold tracking-tight">How the proxy rating works</h1>
        <p className="mt-3 text-muted-foreground">
          Every working proxy gets a score from 0 to 5. It is a quick way to sort a long list: higher means the exit
          address looks more like an ordinary visitor and more sites let it through.
        </p>
      </header>

      <section aria-labelledby="formula">
        <h2 id="formula" className="text-xl font-semibold">
          The formula
        </h2>
        <p className="mt-2 text-muted-foreground">The score is the sum of three parts, rounded to one decimal place.</p>
        <pre className="mt-3 overflow-x-auto rounded-lg border bg-card p-4 font-mono text-sm">
          score = typePoints + reputationPoints + servicePoints
        </pre>
        <Table className="mt-4">
          <TableHeader>
            <TableRow>
              <TableHead>Part</TableHead>
              <TableHead>Points</TableHead>
              <TableHead>Why</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow>
              <TableCell className="font-medium">Type</TableCell>
              <TableCell>Mobile 1.0, residential 0.5, corporate 0.0</TableCell>
              <TableCell className="whitespace-normal">
                Addresses that real people browse from are rarely blocked outright.
              </TableCell>
            </TableRow>
            <TableRow>
              <TableCell className="font-medium">Reputation</TableCell>
              <TableCell>2.0 minus 0.2 per blacklist hit, never below 0</TableCell>
              <TableCell className="whitespace-normal">
                Counts the blacklists that list the proxy&apos;s IPv4 exit address.
              </TableCell>
            </TableRow>
            <TableRow>
              <TableCell className="font-medium">Services</TableCell>
              <TableCell>
                Full check: 2.0 minus 0.2 per failed service, never below 0. Custom selection: 2.0 times services
                reached divided by services selected.
              </TableCell>
              <TableCell className="whitespace-normal">
                Measures whether popular sites answer normally through the proxy.
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p className="mt-4 text-sm text-muted-foreground">
          Example: a corporate proxy listed on 6 blacklists that reaches all 11 services scores 0 + 0.8 + 2.0 = 2.8.
        </p>
        <p className="mt-2 text-sm text-muted-foreground">
          A light check skips the reputation and service tests, so it has no score. A proxy that did not connect has
          no score either; its row shows the reason instead.
        </p>
      </section>

      <section aria-labelledby="bands">
        <h2 id="bands" className="text-xl font-semibold">
          Colour bands
        </h2>
        <p className="mt-2 text-muted-foreground">
          Results show the score as a pill. The band name is written next to the number so the meaning never depends on
          colour alone.
        </p>
        <Table className="mt-4">
          <TableHeader>
            <TableRow>
              <TableHead>Score</TableHead>
              <TableHead>Badge</TableHead>
              <TableHead>What it suggests</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {bands.map((b) => (
              <TableRow key={b.range}>
                <TableCell className="font-medium whitespace-nowrap">{b.range}</TableCell>
                <TableCell>
                  <ScoreBadge score={b.score} />
                </TableCell>
                <TableCell className="whitespace-normal">{b.meaning}</TableCell>
              </TableRow>
            ))}
            <TableRow>
              <TableCell className="font-medium whitespace-nowrap">No score</TableCell>
              <TableCell>
                <ScoreBadge score={null} />
              </TableCell>
              <TableCell className="whitespace-normal">Light check, or the proxy did not respond.</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </section>
    </article>
  );
}
