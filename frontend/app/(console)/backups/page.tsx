import type { Metadata } from "next";
import { BackupsView } from "./backups-view";

export const metadata: Metadata = { title: "Backups" };

export default function Page() {
  return <BackupsView />;
}
