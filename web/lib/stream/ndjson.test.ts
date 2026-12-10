import { describe, expect, it } from "vitest";
import { readNdjson } from "./ndjson";

function streamOf(chunks: string[]): ReadableStream<Uint8Array> {
  const enc = new TextEncoder();
  return new ReadableStream({
    start(c) {
      for (const ch of chunks) c.enqueue(enc.encode(ch));
      c.close();
    },
  });
}

describe("readNdjson", () => {
  it("joins an object split across chunks and parses an unterminated last line", async () => {
    const out: unknown[] = [];
    for await (const o of readNdjson(
      streamOf(['{"a":', '1,"b":"x"}\n\n{"c"', ":2}\n", '{"d":3}']),
    )) {
      out.push(o);
    }
    expect(out).toEqual([{ a: 1, b: "x" }, { c: 2 }, { d: 3 }]);
  });
});
