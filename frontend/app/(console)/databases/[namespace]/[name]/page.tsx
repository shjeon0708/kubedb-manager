import type { Metadata } from "next";
import { DatabaseDetailView } from "./detail-view";

export async function generateMetadata({ params }: { params: Promise<{ name: string }> }): Promise<Metadata> {
  const { name } = await params;
  return { title: name };
}

export default async function Page({ params }: { params: Promise<{ namespace: string; name: string }> }) {
  const { namespace, name } = await params;
  return <DatabaseDetailView namespace={decodeURIComponent(namespace)} name={decodeURIComponent(name)} />;
}
