import type { Metadata } from "next";
import { DatabasesView } from "./databases-view";

export const metadata: Metadata = { title: "Databases" };

export default function Page() {
  return <DatabasesView />;
}
