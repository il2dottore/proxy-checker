// Logo is a probe-and-signal mark drawn from simple shapes, next to the wordmark.
export function Logo({ className }: { className?: string }) {
  return (
    <span className={`inline-flex items-center gap-2 font-semibold tracking-tight ${className ?? ""}`}>
      <svg width="28" height="28" viewBox="0 0 28 28" aria-hidden="true">
        <rect width="28" height="28" rx="7" fill="var(--primary)" />
        <circle cx="12" cy="12" r="5" fill="none" stroke="#fff" strokeWidth="2.2" />
        <path d="M16 16l5 5" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" />
        <circle cx="12" cy="12" r="1.6" fill="#fff" />
      </svg>
      <span className="text-lg">ProxyProbe</span>
    </span>
  );
}
