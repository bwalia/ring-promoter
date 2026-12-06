export function RingMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" aria-hidden className={className}>
      <circle cx="12" cy="12" r="10" stroke="#22c55e" strokeWidth="1.5" strokeDasharray="2 3.2" />
      <circle cx="12" cy="12" r="5.5" stroke="#e5e5e5" strokeWidth="1.5" />
      <circle cx="12" cy="12" r="1.6" fill="#e5e5e5" />
    </svg>
  );
}
