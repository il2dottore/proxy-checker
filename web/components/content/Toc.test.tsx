// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import "@testing-library/jest-dom/vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import { Toc } from "./Toc";

type Callback = (entries: Partial<IntersectionObserverEntry>[]) => void;

// One entry per observe() call, so a test can fire the observer watching a given section.
let watchers: { cb: Callback; el: Element }[] = [];

class MockIntersectionObserver {
  thresholds = [0];
  constructor(private cb: Callback) {}
  observe(el: Element) {
    watchers.push({ cb: this.cb, el });
  }
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}

const items = [
  { id: "formats", title: "Accepted list formats" },
  { id: "protocols", title: "Protocols and IPv6" },
  { id: "rating", title: "How the rating works" },
];

beforeEach(() => {
  watchers = [];
  vi.stubGlobal("IntersectionObserver", MockIntersectionObserver);
  for (const it of items) {
    const el = document.createElement("section");
    el.id = it.id;
    document.body.appendChild(el);
  }
});

afterEach(() => {
  cleanup();
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

describe("Toc", () => {
  it("marks the section that scrolls into view as current", () => {
    render(<Toc items={items} />);
    expect(screen.getAllByRole("link").every((a) => !a.hasAttribute("aria-current"))).toBe(true);

    const { cb, el } = watchers.find((w) => w.el.id === "protocols")!;
    act(() => cb([{ target: el, isIntersecting: true, intersectionRatio: 1 }]));

    expect(screen.getByRole("link", { name: "Protocols and IPv6" })).toHaveAttribute("aria-current", "true");
    expect(screen.getByRole("link", { name: "Accepted list formats" })).not.toHaveAttribute("aria-current");
  });

  it("links each item to its section id", () => {
    render(<Toc items={items} />);
    expect(screen.getByRole("link", { name: "How the rating works" })).toHaveAttribute("href", "#rating");
  });
});
