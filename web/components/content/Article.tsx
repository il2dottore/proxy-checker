import type { ReactNode } from "react";

export type ArticleSection = { id: string; title: string; body: ReactNode };

// Article renders numbered sections; each heading carries the id the table of contents links to.
export function Article({ sections }: { sections: ArticleSection[] }) {
  return (
    <div className="space-y-10">
      {sections.map((s, i) => (
        <section key={s.id} aria-labelledby={s.id} className="scroll-mt-20">
          <h2 id={s.id} className="text-xl font-semibold">
            {i + 1}. {s.title}
          </h2>
          <div className="mt-3 space-y-3 text-muted-foreground">{s.body}</div>
        </section>
      ))}
    </div>
  );
}
