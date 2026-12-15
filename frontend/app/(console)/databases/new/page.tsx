import type { Metadata } from "next";
import { CreateWizard } from "./create-wizard";

export const metadata: Metadata = { title: "Create database" };

export default function Page() {
  return <CreateWizard />;
}
