export function Logo({ className = "size-7" }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={className} aria-hidden>
      <rect width="32" height="32" rx="7" className="fill-brand/15" />
      <ellipse cx="16" cy="9.5" rx="8" ry="3" fill="none" className="stroke-brand" strokeWidth="2" />
      <path d="M8 9.5v13c0 1.7 3.6 3 8 3s8-1.3 8-3v-13M8 16c0 1.7 3.6 3 8 3s8-1.3 8-3" fill="none" className="stroke-brand" strokeWidth="2" />
    </svg>
  );
}
