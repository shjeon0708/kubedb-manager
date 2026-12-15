import type { Metadata } from "next";
import { ClustersView } from "./clusters-view";

export const metadata: Metadata = { title: "Clusters" };

export default function Page() {
  return <ClustersView />;
}
