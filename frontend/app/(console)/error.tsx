"use client";
import { RotateCcw, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";

/** Keeps the shell (sidebar, top bar) usable when a page fails to render. */
export default function ConsoleError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center py-24 text-center">
      <TriangleAlert className="size-8 text-st-warning" aria-hidden />
      <h1 className="mt-4 text-lg font-semibold">This page hit an error</h1>
      <p className="mt-1 max-w-md text-sm text-muted">{error.message || "An unexpected error occurred while rendering."}</p>
      <Button variant="secondary" className="mt-6" onClick={reset}><RotateCcw /> Try again</Button>
    </div>
  );
}
