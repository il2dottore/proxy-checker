export const MAX_PROXIES = 30000;
export const CHUNK_SIZE = 2000;

// preprocessPaste trims lines, drops blanks and exact duplicates, and truncates
// to the per-check limit; `dropped` counts the lines cut by the limit.
export function preprocessPaste(text: string): { lines: string[]; dropped: number } {
  const seen = new Set<string>();
  const lines: string[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (line === "" || seen.has(line)) continue;
    seen.add(line);
    lines.push(line);
  }
  const dropped = Math.max(0, lines.length - MAX_PROXIES);
  return { lines: dropped > 0 ? lines.slice(0, MAX_PROXIES) : lines, dropped };
}

// countLines counts non-empty lines without building a deduplicated list.
export function countLines(text: string): number {
  let n = 0;
  for (const raw of text.split("\n")) if (raw.trim() !== "") n++;
  return n;
}

export function chunk<T>(xs: T[], size = CHUNK_SIZE): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < xs.length; i += size) out.push(xs.slice(i, i + size));
  return out;
}
