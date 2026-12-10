// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import "@testing-library/jest-dom/vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import messages from "@/messages/en.json";
import { row } from "@/lib/results/fixtures";
import { TooltipProvider } from "@/components/ui/tooltip";
import { DeadGroup } from "./DeadGroup";

afterEach(cleanup);

function renderGroup(rows: ReturnType<typeof row>[]) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <TooltipProvider>
        <DeadGroup rows={rows} />
      </TooltipProvider>
    </NextIntlClientProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: /not working/i }));
}

describe("DeadGroup", () => {
  it("flags a dead row whose proxy intercepts TLS", () => {
    renderGroup([row("a", { alive: false, tlsIntercepted: true })]);
    expect(screen.getByText("TLS intercepted")).toBeInTheDocument();
  });

  it("shows no badge for a plain dead row", () => {
    renderGroup([row("a", { alive: false, tlsIntercepted: false })]);
    expect(screen.queryByText("TLS intercepted")).not.toBeInTheDocument();
  });
});
