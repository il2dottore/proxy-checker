// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import "@testing-library/jest-dom/vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import messages from "@/messages/en.json";
import { row } from "@/lib/results/fixtures";
import type { ResultRow } from "@/lib/results/types";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ResultsTable } from "./ResultsTable";

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal("ResizeObserver", StubResizeObserver);

afterEach(cleanup);

function renderTable(rows: ResultRow[], mode: "light" | "full" | "custom" = "full") {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <TooltipProvider>
        <ResultsTable rows={rows} mode={mode} archived={false} />
      </TooltipProvider>
    </NextIntlClientProvider>,
  );
}

const proxyOrder = () =>
  screen
    .getAllByTestId("proxy-cell")
    .map((c) => c.textContent?.trim() ?? "");

function header(name: string) {
  return screen.getByRole("columnheader", { name: new RegExp(name, "i") });
}

describe("ResultsTable sorting", () => {
  const rows = [
    row("a", { proxy: "1.1.1.1:1", score: 3, blacklists: { count: 5, lists: [], ip: "1", limitedData: false }, services: { ok: 1, total: 2, items: [] }, protocols: { http: { ok: true, latencyMs: 300, exitIp: "1", error: null } } }),
    row("b", { proxy: "2.2.2.2:2", score: 4.5, blacklists: { count: 0, lists: [], ip: "2", limitedData: false }, services: { ok: 2, total: 2, items: [] }, protocols: { http: { ok: true, latencyMs: 100, exitIp: "2", error: null } } }),
    row("c", { proxy: "3.3.3.3:3", score: null, blacklists: null, services: null, protocols: { http: { ok: true, latencyMs: 200, exitIp: "3", error: null } } }),
  ];

  const A = "1.1.1.1:1";
  const B = "2.2.2.2:2";
  const C = "3.3.3.3:3";
  // Rows without a value (C for rating, blacklists and services) stay last in both directions.
  it.each([
    ["Rating", [A, B, C], [B, A, C]],
    ["Latency", [B, C, A], [A, C, B]],
    ["Blacklists", [B, A, C], [A, B, C]],
    ["Services", [A, B, C], [B, A, C]],
  ])("sorts by %s and toggles aria-sort", (name, asc, desc) => {
    renderTable(rows);
    expect(header(name)).toHaveAttribute("aria-sort", "none");
    const btn = within(header(name)).getByRole("button");
    fireEvent.click(btn);
    expect(header(name)).toHaveAttribute("aria-sort", "ascending");
    expect(proxyOrder()).toEqual(asc);
    fireEvent.click(btn);
    expect(header(name)).toHaveAttribute("aria-sort", "descending");
    expect(proxyOrder()).toEqual(desc);
  });

  it("sorts by location", () => {
    renderTable(rows);
    fireEvent.click(within(header("Location")).getByRole("button"));
    expect(header("Location")).toHaveAttribute("aria-sort", "ascending");
    fireEvent.click(within(header("Location")).getByRole("button"));
    expect(header("Location")).toHaveAttribute("aria-sort", "descending");
  });
});

describe("ResultsTable pagination", () => {
  const many = Array.from({ length: 120 }, (_, i) => row(`id${i}`, { proxy: `10.0.0.${i}:80` }));

  it("defaults to 20 rows and pages of 50 give page 1 of 3", () => {
    renderTable(many);
    expect(screen.getAllByTestId("proxy-cell")).toHaveLength(20);
    expect(screen.getByText("page 1 of 6")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Rows per page"), { target: { value: "50" } });
    expect(screen.getAllByTestId("proxy-cell")).toHaveLength(50);
    expect(screen.getByText("page 1 of 3")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Last page" }));
    expect(screen.getAllByTestId("proxy-cell")).toHaveLength(20);
    expect(screen.getByText("page 3 of 3")).toBeInTheDocument();
  });

  it("shows page 1 of 1 and an empty state with no rows", () => {
    renderTable([]);
    expect(screen.getByText("page 1 of 1")).toBeInTheDocument();
    expect(screen.getByText("No proxies match yet.")).toBeInTheDocument();
  });
});

describe("ResultsTable rows", () => {
  it("makes a truncated proxy focusable and shows the full value in a tooltip", async () => {
    renderTable([row("a", { proxy: "[2001:db8:aaaa:bbbb:cccc::1]:8080" })]);
    const cell = screen.getByTestId("proxy-cell").querySelector("[tabindex='0']") as HTMLElement;
    expect(cell).not.toBeNull();
    act(() => cell.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent("[2001:db8:aaaa:bbbb:cccc::1]:8080");
  });

  it("shows the error text for a dead row and no geo", () => {
    const dead = row("d", {
      proxy: "5.5.5.5:99",
      alive: false,
      score: null,
      geo: null,
      ipType: null,
      displayProtocol: null,
      exitIpV4: null,
      protocols: {
        http: { ok: false, latencyMs: 0, exitIp: null, error: { code: "timeout", text: "The proxy did not answer in time." } },
      },
      blacklists: null,
      services: null,
      scoreBreakdown: null,
    });
    renderTable([row("a"), dead]);
    fireEvent.click(screen.getByRole("button", { name: /1 not working/ }));
    expect(screen.getByText("5.5.5.5:99")).toBeInTheDocument();
    expect(screen.getByText(/The proxy did not answer in time\./)).toBeInTheDocument();
    expect(screen.getAllByText(/Guadalajara/)).toHaveLength(1);
  });

  it("shows the score breakdown lines in the exact format", () => {
    renderTable([
      row("a", {
        score: 2.1,
        scoreBreakdown: { type: 0.5, reputation: 1.6, services: 0 },
        blacklists: { count: 2, lists: [], ip: "9.9.9.9", limitedData: false },
        services: { ok: 0, total: 11, items: [] },
      }),
    ]);
    fireEvent.click(screen.getByRole("button", { name: /rating breakdown/i }));
    expect(screen.getByText("IP type: 0.5 / 1 (Residential)")).toBeInTheDocument();
    expect(screen.getByText("Blacklists: 1.6 / 2 (2 hits)")).toBeInTheDocument();
    expect(screen.getByText("Services: 0.0 / 2 (11 unavailable)")).toBeInTheDocument();
    expect(screen.getByText("Final: 2.1")).toBeInTheDocument();
  });

  it("shows a dash for the rating of a Light row", () => {
    renderTable([row("a", { score: null, scoreBreakdown: null, services: null })], "light");
    const cell = screen.getByTestId("rating-cell");
    expect(cell).toHaveTextContent("—");
    expect(screen.queryByRole("button", { name: /rating breakdown/i })).toBeNull();
  });

  it("shows the limited-data note for a limitedData row", () => {
    renderTable([
      row("a", { blacklists: { count: 0, lists: [], ip: "2001:db8::1", limitedData: true } }),
    ]);
    fireEvent.click(screen.getByRole("button", { name: /0 blacklist hits/ }));
    expect(screen.getByText(/Limited data/)).toBeInTheDocument();
    expect(screen.getByText("Looked up: 2001:db8::1")).toBeInTheDocument();
  });

  it("shows checking placeholders for a protocols-stage row", () => {
    renderTable([row("a", { stage: "protocols", score: null, blacklists: null, services: null, scoreBreakdown: null })]);
    expect(screen.getAllByText("checking…").length).toBeGreaterThan(0);
  });
});
