import { Callout } from "@/components/content/Callout";
import type { ArticleSection } from "@/components/content/Article";
import type { FaqItem } from "@/components/content/Faq";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Link } from "@/i18n/navigation";

const formats: { format: string; example: string; note: string }[] = [
  { format: "host:port", example: "203.0.113.10:8080", note: "No credentials; the scheme is detected." },
  { format: "user:pass@host:port", example: "alice:s3cret@203.0.113.10:8080", note: "Credentials before the host." },
  { format: "scheme://host:port", example: "socks5://203.0.113.10:1080", note: "Fixes the protocol." },
  {
    format: "scheme://user:pass@host:port",
    example: "http://alice:s3cret@203.0.113.10:3128",
    note: "Protocol and credentials.",
  },
  { format: "host:port:user:pass", example: "203.0.113.10:8080:alice:s3cret", note: "Colon-separated credentials." },
  { format: "[ipv6]:port", example: "[2001:db8::1]:8080", note: "IPv6 must be in brackets when a port follows." },
];

export const homeSections: ArticleSection[] = [
  {
    id: "what-it-tests",
    title: "What this checker tests",
    body: (
      <>
        <p>
          For every proxy in your list the checker opens a connection through it and records whether it works, how
          long it takes to respond, and which protocol it speaks. It also finds the address the outside world sees
          when you use it, and looks up the country, the network and the kind of address that is.
        </p>
        <p>
          A full check goes further: it looks the exit address up in a set of blacklists and tries to reach a group of
          popular services through the proxy. A light check stops after the connection test, which is faster when you
          only need to know which entries are alive.
        </p>
      </>
    ),
  },
  {
    id: "formats",
    title: "Accepted list formats",
    body: (
      <>
        <p>Put one proxy per line. Mixed formats in the same list are fine.</p>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Format</TableHead>
              <TableHead>Example</TableHead>
              <TableHead>Notes</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {formats.map((f) => (
              <TableRow key={f.format}>
                <TableCell className="font-mono text-xs whitespace-nowrap">{f.format}</TableCell>
                <TableCell className="font-mono text-xs whitespace-nowrap">{f.example}</TableCell>
                <TableCell className="whitespace-normal">{f.note}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <p>
          Empty lines and lines that start with <code className="font-mono">#</code> are skipped, so you can keep
          comments in the list. A single check accepts at most 30,000 proxies. The examples use addresses reserved for
          documentation.
        </p>
      </>
    ),
  },
  {
    id: "protocols",
    title: "Protocols and IPv6",
    body: (
      <>
        <p>
          The supported schemes are <code className="font-mono">http</code>, <code className="font-mono">https</code>,{" "}
          <code className="font-mono">socks4</code>, <code className="font-mono">socks4a</code>,{" "}
          <code className="font-mono">socks5</code> and <code className="font-mono">socks5h</code>. The last one is
          SOCKS5 where the proxy, not your machine, resolves host names.
        </p>
        <p>
          When a line has no scheme you can let the checker try the protocols itself, or pick the protocols to try in
          the form. IPv6 addresses must be written in square brackets as soon as a port follows, for example{" "}
          <code className="font-mono">[2001:db8::1]:8080</code>; without the brackets the port cannot be told apart
          from the address.
        </p>
      </>
    ),
  },
  {
    id: "rating",
    title: "How the rating works",
    body: (
      <>
        <p>
          Working proxies with a full check get a score from 0 to 5. It adds points for the type of address, subtracts
          for each blacklist that lists it, and rewards reaching the services you selected. Light checks and proxies
          that did not connect have no score.
        </p>
        <p>
          The exact points and colour bands are on the{" "}
          <Link href="/rating" className="font-medium text-foreground underline underline-offset-4">
            rating page
          </Link>
          .
        </p>
      </>
    ),
  },
  {
    id: "ip-types",
    title: "IP types",
    body: (
      <>
        <p>
          The exit address is classified as mobile, residential or corporate, based on the network that owns it. Mobile
          and residential addresses look like ordinary visitors, so sites tend to trust them more. Corporate ranges,
          which include hosting and cloud providers, are the most likely to be rate limited or blocked.
        </p>
        <p>
          The classification comes from published network and cloud ranges that are refreshed regularly. It is a good
          guide, not a guarantee, because networks are sometimes reassigned.
        </p>
      </>
    ),
  },
  {
    id: "blacklists",
    title: "Blacklists",
    body: (
      <>
        <p>
          Blacklists collect addresses reported for spam, abuse or attacks. In a full check the checker looks up the
          proxy&apos;s IPv4 exit address in each list and shows how many of them contain it.
        </p>
        <p>
          The lists are refreshed every 12 hours. A listing does not always mean the proxy is bad, but a long-running
          shared proxy with many hits is likely to be refused by sites that use the same lists.
        </p>
      </>
    ),
  },
  {
    id: "services",
    title: "Service reachability",
    body: (
      <>
        <p>
          Many sites treat traffic from proxies differently. The checker requests a set of popular services through
          each proxy and notes whether the service answered normally, was blocked, or could not be reached at all.
        </p>
        <p>
          You can test all services or pick only those you care about. Only the start of each response is read, so the
          test stays fast and does not download full pages.
        </p>
      </>
    ),
  },
  {
    id: "privacy",
    title: "Privacy of your list",
    body: (
      <>
        <p>
          Your list is used to run the check and to show you the results, nothing more. Results are kept for a limited
          time so you can come back to the page while a check is running or just finished.
        </p>
        <Callout title="Credentials">
          Usernames and passwords from your list are never stored beyond 30 minutes. They are kept encrypted only while
          the check needs them, are never written to logs, and are not shown in the results.
        </Callout>
      </>
    ),
  },
];

export const homeFaq: FaqItem[] = [
  {
    q: "How many proxies can I check at once?",
    a: "Up to 30,000 per check. Large lists are sent to the server in chunks, and results appear as they arrive.",
  },
  {
    q: "Why does a proxy show as dead when it works elsewhere?",
    a: "The checker connects from our servers, so a proxy that only accepts connections from your own address, or that requires a different protocol than the one tried, will fail here. Choose the protocol in the form if you know it.",
  },
  {
    q: "What timeout should I use?",
    a: "The default is 10 seconds. Slow or distant proxies may need more, up to 60 seconds in the form, but a higher value makes the whole check take longer.",
  },
  {
    q: "Can I load a list from a file or a link?",
    a: "Yes. Paste the list, upload a plain text file of up to 5 MB, or give a link to a text file. Links must use http or https.",
  },
  {
    q: "How long are my results available?",
    a: "A check and its results are kept for 30 minutes after it is created, then removed. Export what you need before then.",
  },
  {
    q: "Why is there no score for some proxies?",
    a: "A score needs a full check and a working connection. Light checks and proxies that did not connect show their status instead.",
  },
];
