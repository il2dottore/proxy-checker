/** Parses an NDJSON byte stream, tolerating lines split across chunks. */
export async function* readNdjson(
  body: ReadableStream<Uint8Array>,
): AsyncGenerator<unknown> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let pending = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      pending += decoder.decode(value, { stream: true });
      let nl = pending.indexOf("\n");
      while (nl >= 0) {
        const line = pending.slice(0, nl).trim();
        pending = pending.slice(nl + 1);
        if (line) yield JSON.parse(line);
        nl = pending.indexOf("\n");
      }
    }
    pending += decoder.decode();
    const last = pending.trim();
    if (last) yield JSON.parse(last);
  } finally {
    reader.releaseLock();
  }
}
